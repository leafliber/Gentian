package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func dueMailEvents(t *testing.T, a *App, at time.Time) Prefs {
	t.Helper()
	cfg := sampleSMTP()
	a.smtp.Store(&cfg)
	storageExec(t, a.db, "INSERT INTO docs(id,game,hash,body,state) VALUES('notice','ys','h','{}','rules')")
	for _, ev := range []Event{
		{ID: "opening", Title: "春日挑战", Start: at.Add(14 * time.Minute).Format(time.RFC3339)},
		{ID: "closing", Title: "庆典商店", End: at.Add(59 * time.Minute).Format(time.RFC3339)},
		{ID: "later", Title: "下期活动", Start: at.Add(30 * time.Minute).Format(time.RFC3339)},
	} {
		ev.Game, ev.Kind, ev.Doc = "ys", "event", "notice"
		storageExec(t, a.db, "INSERT INTO events VALUES(?,?,?,0,unixepoch())", ev.ID, ev.Doc, pack(ev))
	}
	return Prefs{Email: true, Games: map[string]Rule{"ys": {Types: []string{"event"}, Before: 15, Last: 60}}}
}

func TestMailDigestAcrossSubscriptions(t *testing.T) {
	a := testApp(t)
	at := time.Now().In(cn).Truncate(time.Minute)
	p := dueMailEvents(t, a, at)
	single := p
	single.Completed = map[string]bool{"closing": true}
	single.MuteChanges = true
	testPlayer(t, a, "single", single)
	rule := p.Games["ys"]
	rule.Codes = &codeRule{Mode: "each"}
	p.Games["ys"] = rule
	p.Games["sr"] = Rule{Tasks: map[string]string{"daily": ""}}
	p.Routine.Daily = at.Format("15:04")
	testPlayer(t, a, "mixed", p)
	d := notice()
	runNotice(t, a, d)
	d.Text = strings.Replace(d.Text, "04/10", "04/12", 1)
	changed := runNotice(t, a, d)
	drop := saveBatch(t, a, at.Unix()-90, sampleBatch(at.Unix()-90, "DIGESTCODE"))
	all, err := targets(a.db)
	if err != nil {
		t.Fatal(err)
	}
	sent := map[string]mailMessage{}
	a.mail = func(_ context.Context, _ smtpConfig, to string, m mailMessage) error {
		if _, exists := sent[to]; exists {
			t.Fatalf("duplicate message to %s", to)
		}
		sent[to] = m
		return nil
	}
	for range 2 {
		a.dispatchAt(t.Context(), all, at, deliverNow)
	}
	if len(sent) != 2 || sqlCount(t, a, "deliveries WHERE done=1 AND attempts=1") != 6 || sqlCount(t, a, "change_outbox") != 0 || sqlCount(t, a, "code_jobs") != 0 {
		t.Fatal("wrong number of emails or incomplete delivery tracking", len(sent))
	}
	m := sent["mixed@example.org"]
	if !strings.Contains(m.Subject, "5 条订阅提醒") || strings.Contains(m.Subject+m.Preview, "DIGESTCODE") {
		t.Fatal(m.Subject, m.Preview)
	}
	for _, body := range []string{m.Text, m.HTML} {
		for _, want := range []string{"春日挑战", "庆典商店", "2091-04-10", "2091-04-12", "DIGESTCODE", "每日实训",
			eventPath("opening"), eventPath("closing"), eventPath(changed.ID), eventPath(drop.ID), "/subscriptions/tasks"} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %q from digest", want)
			}
		}
		if strings.Contains(body, "下期活动") || strings.Index(body, "庆典商店") > strings.Index(body, "春日挑战") || strings.Count(body, "管理订阅") != 1 {
			t.Fatal("incorrect timing, priority or footer")
		}
	}
	one := sent["single@example.org"]
	if !strings.Contains(one.Subject, "春日挑战") || strings.Contains(one.Text, "订阅汇总") || strings.Contains(one.Text, "庆典商店") || strings.Contains(one.Text, "DIGESTCODE") {
		t.Fatal("account isolation or single notification format lost", one.Text)
	}
}

func TestMailDigestRetryAndLateChecks(t *testing.T) {
	a := testApp(t)
	p := dueMailEvents(t, a, time.Now())
	testPlayer(t, a, "user", p)
	var queued []func()
	a.dispatch(t.Context(), func(_ target, _ string, send func()) { queued = append(queued, send) })
	if len(queued) != 1 {
		t.Fatal("expected one queued batch", len(queued))
	}
	send := queued[0]
	var sent []mailMessage
	a.mail = func(_ context.Context, _ smtpConfig, _ string, m mailMessage) error {
		sent = append(sent, m)
		if len(sent) == 1 {
			return errors.New("relay unavailable")
		}
		return nil
	}
	storageExec(t, a.db, "UPDATE accounts SET email='replacement@example.org'")
	send()
	storageExec(t, a.db, "UPDATE accounts SET email='user@example.org'; INSERT INTO paused_notifications VALUES('user')")
	send()
	if len(sent) != 0 || sqlCount(t, a, "deliveries") != 0 {
		t.Fatal("stale recipient or pause consumed delivery attempts")
	}
	storageExec(t, a.db, "DELETE FROM paused_notifications")
	send()
	send()
	if len(sent) != 1 || !strings.Contains(sent[0].Subject, "2 条订阅提醒") || sqlCount(t, a, "deliveries WHERE done=0 AND attempts=1 AND retry>unixepoch()") != 2 {
		t.Fatal("failed digest was not backed off as a unit")
	}
	storageExec(t, a.db, "UPDATE deliveries SET retry=0")
	p.Completed = map[string]bool{"closing": true}
	storageExec(t, a.db, "UPDATE accounts SET prefs=?", pack(p))
	send()
	send()
	if len(sent) != 2 || !strings.Contains(sent[1].Subject, "春日挑战") || strings.Contains(sent[1].Text, "庆典商店") ||
		sqlCount(t, a, "deliveries WHERE done=1 AND attempts=2") != 1 || sqlCount(t, a, "deliveries WHERE done=0 AND attempts=1") != 1 {
		t.Fatal("retry included completed items or lost individual delivery state")
	}
	// A stale sweep can still contain a delivered item. The atomic claim
	// must exclude it from the body even if it passes the live checks.
	p.Completed = nil
	storageExec(t, a.db, "UPDATE accounts SET prefs=?", pack(p))
	send()
	if len(sent) != 3 || !strings.Contains(sent[2].Subject, "庆典商店") || strings.Contains(sent[2].Text, "春日挑战") || sqlCount(t, a, "deliveries WHERE done=1") != 2 {
		t.Fatal("partial claim repeated an already delivered reminder")
	}
}

func TestDigestKeepsSeparateTasksAndPush(t *testing.T) {
	a := testApp(t)
	at := time.Now().In(cn).Truncate(time.Minute)
	p := dueMailEvents(t, a, at)
	p.Games["sr"] = Rule{Tasks: map[string]string{"daily": ""}}
	p.Games["ak"] = Rule{Tasks: map[string]string{"daily": ""}}
	p.Routine = routineSettings{Daily: at.Format("15:04"), Separate: true}
	enablePush(t, a, testPlayer(t, a, "user", p), "push")
	push, tasks, digest := 0, 0, 0
	a.pushClient.Transport = roundTrip(func(_ *http.Request) (*http.Response, error) {
		push++
		return reply(201, ""), nil
	})
	a.mail = func(_ context.Context, _ smtpConfig, _ string, m mailMessage) error {
		switch {
		case strings.Contains(m.Subject, "周期任务提醒"):
			tasks++
		case strings.Contains(m.Subject, "2 条订阅提醒") && !strings.Contains(m.Text, "周期任务"):
			digest++
		default:
			t.Fatal(m.Subject)
		}
		return nil
	}
	all, err := targets(a.db)
	if err != nil {
		t.Fatal(err)
	}
	a.dispatchAt(t.Context(), all, at, deliverNow)
	if push != 4 || tasks != 2 || digest != 1 || sqlCount(t, a, "deliveries WHERE done=1") != 8 {
		t.Fatal("task preference or push behavior changed", push, tasks, digest)
	}
}
