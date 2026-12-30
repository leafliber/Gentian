package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func runNotice(t *testing.T, a *App, d Document) Event {
	t.Helper()
	if e := a.ingest(findGame(d.Game), []Document{d}); e != nil {
		t.Fatal(e)
	}
	if ok, e := a.process(context.Background()); e != nil || !ok {
		t.Fatalf("processing %s: %v (%v)", d.ID, e, ok)
	}
	events, e := fetchEvents(a.db, "WHERE doc=?", d.ID)
	if e != nil || len(events) != 1 {
		t.Fatalf("expected one event: %+v (%v)", events, e)
	}
	return events[0]
}

func sqlCount(t *testing.T, a *App, query string, args ...any) int {
	t.Helper()
	var n int
	if e := a.db.QueryRow("SELECT count(*) FROM "+query, args...).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}

func notice() Document {
	return Document{ID: "ys-n811", Game: "ys", Title: "春日活动", Text: "活动时间 2091/04/01 10:00 ~ 2091/04/10 18:00", originalContent: "<p>初稿</p>"}
}
func mailingList(t *testing.T, a *App, id string) Prefs {
	t.Helper()
	p := Prefs{Email: true, Games: map[string]Rule{"ys": {Types: []string{"event"}, Before: 60, Last: 1440}}}
	for k, v := range map[string]Prefs{
		"fan": p, "override": {Email: true, Overrides: map[string]bool{id: true}},
		"silent": {Email: true, Games: p.Games, Overrides: map[string]bool{id: false}},
		"mute":   {Email: true, Games: p.Games, MuteChanges: true}, "completed": {Email: true, Games: p.Games, Completed: map[string]bool{id: true}},
		"paused": p, "other": {Email: true, Games: map[string]Rule{"sr": {Types: []string{"event"}}}},
		"category":   {Email: true, Games: map[string]Rule{"ys": {Types: []string{"banner"}}}},
		"no-channel": {Games: p.Games},
	} {
		if _, e := a.db.Exec("INSERT INTO accounts(id,created,email,prefs) VALUES(?,unixepoch(),?,?)", k, k+"@example.org", pack(v)); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := a.db.Exec("INSERT INTO paused_notifications VALUES('paused');INSERT INTO devices(id,uid,body) VALUES('browser','fan','test')"); e != nil {
		t.Fatal(e)
	}
	return p
}
func TestOfficialChangeLifecycle(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.org")
	a := testApp(t)
	d := notice()
	first := runNotice(t, a, d)
	p := mailingList(t, a, first.ID)
	if e := a.ingest(games[0], []Document{d}); e != nil {
		t.Fatal(e)
	}
	if ok, e := a.process(context.Background()); e != nil || ok {
		t.Fatal("duplicate requeued")
	}
	d.Text += "。奖励为测试材料。"
	d.originalContent = "<p>修订文案</p>"
	same := runNotice(t, a, d)
	if same.Sequence != first.Sequence || sqlCount(t, a, "change_outbox") != 0 {
		t.Fatal("copy edit sent a notification")
	}
	d.Text = strings.Replace(d.Text, "04/10", "04/12", 1)
	d.originalContent = "<p>改期</p>"
	v := runNotice(t, a, d)
	if v.ID != first.ID || v.Sequence != 1 || !strings.Contains(calendarBody([]Event{v}, p, ""), "DTEND:20910412T100000Z") {
		t.Fatalf("bad calendar %+v", v)
	}
	if sqlCount(t, a, "change_outbox") != 3 || sqlCount(t, a, "change_outbox WHERE channel='browser'") != 1 {
		t.Fatal("wrong channel selection")
	}
	path := "admin/docs/" + d.ID
	var detail struct{ Original string }
	if err := json.Unmarshal(call(a, "GET", path, "", a.admin).Body.Bytes(), &detail); err != nil || detail.Original != d.originalContent {
		t.Fatal("announcement detail does not match its latest revision", err)
	}
	if call(a, "GET", path+"/revisions", "", "").Code != 401 {
		t.Fatal("revision leak")
	}
	history := call(a, "GET", path+"/revisions", "", a.admin)
	var revisions struct{ Items []revisionItem }
	if json.Unmarshal(history.Body.Bytes(), &revisions) != nil || len(revisions.Items) != 3 || revisions.Items[2].Original != "<p>初稿</p>" || !strings.Contains(revisions.Items[0].Changes[0].Before, "04/10") {
		t.Fatal(history.Body.String())
	}
	if !strings.Contains(call(a, "GET", path, "", a.admin).Body.String(), `"recipients":2`) {
		t.Fatal("missing audit")
	}
	if call(a, "POST", path+"/reparse", "{}", a.admin).Code != 200 {
		t.Fatal("reparse")
	}
	if ok, e := a.process(context.Background()); !ok || e != nil {
		t.Fatal(e)
	}
	if sqlCount(t, a, "doc_revisions") != 3 || sqlCount(t, a, "change_outbox") != 3 {
		t.Fatal("reparse created new version")
	}
	// Subscribe and unsubscribe after publication. Only the original, still active recipient gets mail.
	if _, e := a.db.Exec(`UPDATE accounts SET prefs='{}' WHERE id='override';
         DELETE FROM devices; INSERT INTO accounts(id,email,prefs) VALUES('late','late@example.org',?)`, pack(p)); e != nil {
		t.Fatal(e)
	}
	sent := 0
	a.mail = func(_ context.Context, _ smtpConfig, to string, msg mailMessage) error {
		sent++
		subject, body := msg.Subject, msg.Text
		if to != "fan@example.org" || !strings.Contains(subject, "时间变更") || !strings.Contains(body, "04-10") || !strings.Contains(body, "04-12") || !strings.Contains(body, v.ID) {
			t.Fatal(to, subject, body)
		}
		return nil
	}
	a.dispatch(context.Background())
	a.dispatch(context.Background())
	if sent != 1 || sqlCount(t, a, "change_outbox") != 0 || sqlCount(t, a, "deliveries WHERE done=1") != 1 {
		t.Fatal("delivery not idempotent", sent)
	}
	d.Text += "。本次活动已取消。"
	cancelled := runNotice(t, a, d)
	if !cancelled.Cancelled || sqlCount(t, a, "change_outbox") != 2 || !strings.Contains(calendarBody([]Event{cancelled}, p, ""), "STATUS:CANCELLED") {
		t.Fatal("missing cancellation")
	}
}

func TestCoalescedChangesSurviveRestart(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.org")
	a := testApp(t)
	d := notice()
	original := runNotice(t, a, d)
	mailingList(t, a, original.ID)
	if _, e := a.db.Exec("DELETE FROM devices"); e != nil {
		t.Fatal(e)
	}
	d.Text += "。结束时间延长至2091/04/13 12:00。"
	v := runNotice(t, a, d)
	if v.ID != original.ID || !strings.Contains(v.End, "04-13") {
		t.Fatalf("extended: %+v", v)
	}
	d.Text = strings.Replace(d.Text, "04/13", "04/15", 1)
	runNotice(t, a, d)
	if e := a.db.Close(); e != nil {
		t.Fatal(e)
	}
	b, e := openApp(a.dir, a.origin)
	if e != nil {
		t.Fatal(e)
	}
	defer b.db.Close()
	n := 0
	b.mail = func(_ context.Context, _ smtpConfig, to string, msg mailMessage) error {
		n++
		body := msg.Text
		if !strings.Contains(body, "04-10") || !strings.Contains(body, "04-15") || strings.Contains(body, "04-13") {
			t.Fatal(body)
		}
		if n == 1 {
			return errors.New("smtp unavailable")
		}
		return nil
	}
	b.dispatch(context.Background())
	b.dispatch(context.Background())
	if n != 2 || sqlCount(t, b, "change_outbox") != 1 {
		t.Fatal("retry state", n)
	}
	b.db.Exec("UPDATE deliveries SET retry=0")
	b.dispatch(context.Background())
	if n != 3 || sqlCount(t, b, "change_outbox") != 0 {
		t.Fatal("retry failed", n)
	}
	d.Text = "本次活动延期，具体时间另行通知。"
	suspended := runNotice(t, b, d)
	if !suspended.Tentative || suspended.Cancelled || suspended.ID != v.ID || sqlCount(t, b, "change_outbox") != 2 {
		t.Fatal("uncertain deadline not withdrawn", suspended)
	}
	d.Text = "活动时间 2091/05/01 10:00 ~ 2091/05/05 12:00"
	restored := runNotice(t, b, d)
	if restored.ID != v.ID || restored.Tentative || sqlCount(t, b, "change_outbox") != 2 {
		t.Fatal("not restored", restored)
	}
}
func TestCompleteDateEvidence(t *testing.T) {
	for _, tc := range []struct {
		text, quote, raw string
		valid            bool
	}{
		{"活动时间 2091/11/20 13:00", "1/20 13:00", "1/20 13:00", false},
		{"活动时间 2091/11/20 13:00", "2091/11/20", "2091/11/20", false},
		{"4.2版本限时活动", "4.2", "4.2", false},
		{"补偿对象 2091/04/11 12:00", "2091/04/11 12:00", "2091/04/11 12:00", false},
		{"活动 2091/02/29", "2091/02/29", "2091/02/29", false},
		{"活动 2091/01/01 10:00 调整为 2091/01/03 10:00", "2091/01/01 10:00", "2091/01/01 10:00", false},
		{"活动 2091/01/01 10:00 调整为 2091/01/03 10:00", "2091/01/03 10:00", "2091/01/03 10:00", true},
		{"活动 1月3日 19：30", "1月3日 19：30", "1月3日 19：30", true},
		{"活动 2091-03-02", "2091-03-02", "2091-03-02", true},
	} {
		ev, why := checkSuggestion(Document{Text: tc.text, Reference: "2090-12-22"}, suggestion{Title: "活动", Kind: "event", Evidence: tc.quote, Start: tc.raw}, false)
		if (why == "") != tc.valid || tc.valid && !strings.HasPrefix(ev.Start, "2091") {
			t.Errorf("%s -> %s %s", tc.text, ev.Start, why)
		}
	}
}
func TestEditDuringModelRead(t *testing.T) {
	a := testApp(t)
	d := notice()
	runNotice(t, a, d)
	call(a, "PUT", "admin/config", pack(patch{Config: defaults(), Key: "local-test"}), a.admin)
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		d.Text = strings.Replace(d.Text, "04/10", "04/20", 1)
		if e := a.ingest(games[0], []Document{d}); e != nil {
			t.Fatal(e)
		}
		return reply(200, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"events\":[]}"}]}]}`), nil
	})
	if ok, e := a.process(context.Background()); !ok || e != nil {
		t.Fatal(e)
	}
	if sqlCount(t, a, "docs WHERE state='queued'") != 1 || sqlCount(t, a, "doc_history WHERE trace IS NOT NULL") != 1 {
		t.Fatal("stale model overwrote newer version")
	}
	if ok, e := a.process(context.Background()); !ok || e != nil {
		t.Fatal(e)
	}
	events, _ := a.allEvents()
	if !strings.Contains(events[0].End, "04-20") {
		t.Fatal("new revision not processed")
	}
}

func TestCalendarModesAndCompleted(t *testing.T) {
	ev := Event{ID: "ys-event", Game: "ys", Kind: "event", Start: "2091-01-02T10:00:00+08:00", End: "2091-01-10T10:00:00+08:00", Sequence: 4}
	p := Prefs{CalendarAlarms: true, Games: map[string]Rule{"ys": {Types: []string{"event"}, Before: 60, Last: 1440}}}
	for _, mode := range []string{"", "full", "both", "start", "end"} {
		p.CalendarMode = mode
		body := calendarBody([]Event{ev}, p, "")
		nodes, alarms := 1, 2
		if mode == "both" {
			nodes = 2
		}
		if mode == "start" || mode == "end" {
			alarms = 1
		}
		if strings.Count(body, "BEGIN:VEVENT") != nodes || strings.Count(body, "SEQUENCE:4") != nodes || strings.Count(body, "BEGIN:VALARM") != alarms || (mode == "" || mode == "full") != strings.Contains(body, "DTEND:") {
			t.Fatal(mode, body)
		}
	}
	p.CalendarMode = "both"
	ev.Start = ""
	if body := calendarBody([]Event{ev}, p, ""); !strings.Contains(body, "UID:ys-event-end@") || strings.Contains(body, "-start@") || !strings.Contains(body, "RELATED=START:-PT1440M") {
		t.Fatal(body)
	}
	p.Completed = map[string]bool{ev.ID: true}
	if body := calendarBody([]Event{ev}, p, ""); !strings.Contains(body, "BEGIN:VEVENT") || strings.Contains(body, "VALARM") || p.wantsChange(ev) {
		t.Fatal(body)
	}
	p.CalendarMode = "unknown"
	if p.valid() {
		t.Fatal("unknown calendar mode")
	}
}

func TestPushChangeCoalescing(t *testing.T) {
	a := testApp(t)
	d := notice()
	first := runNotice(t, a, d)
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subscription := pack(map[string]any{
		"endpoint": "https://push.example.org/local-test",
		"keys": map[string]string{
			"auth":   base64.RawURLEncoding.EncodeToString(random(16)),
			"p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		},
	})
	if _, err = a.db.Exec("INSERT INTO accounts(id,created,prefs) VALUES('u',unixepoch(),?)", pack(Prefs{Overrides: map[string]bool{first.ID: true}})); err != nil {
		t.Fatal(err)
	}
	if _, err = a.db.Exec("INSERT INTO devices(id,uid,body) VALUES('test','u',?)", a.seal(subscription)); err != nil {
		t.Fatal(err)
	}
	deliveries := 0
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		deliveries++
		if r.URL.Host != "push.example.org" || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("Authorization") == "" {
			t.Fatal("push transport")
		}
		return reply(201, ""), nil
	})
	d.Text = strings.Replace(d.Text, "04/10", "04/15", 1)
	runNotice(t, a, d)
	runNotice(t, a, notice())
	a.dispatch(context.Background())
	if deliveries != 0 || sqlCount(t, a, "change_outbox") != 0 {
		t.Fatal("reverted edit delivered")
	}
	runNotice(t, a, d)
	a.dispatch(context.Background())
	a.dispatch(context.Background())
	if deliveries != 1 || sqlCount(t, a, "deliveries WHERE done=1") != 1 {
		t.Fatal("expected one successful push", deliveries)
	}
}

func TestPhaseMatchingAndNewYear(t *testing.T) {
	a := testApp(t)
	d := notice()
	d.Text = "投稿征集阶段 2090/12/20 10:00 ~ 1月2日 23:59。作品评审期 2091/01/05 10:00 ~ 2091/01/10 18:00"
	if e := a.ingest(games[0], []Document{d}); e != nil {
		t.Fatal(e)
	}
	if _, e := a.process(context.Background()); e != nil {
		t.Fatal(e)
	}
	list, e := a.allEvents()
	if e != nil || len(list) != 2 || !strings.HasPrefix(list[0].End, "2091-01-02") {
		t.Fatal(list, e)
	}
	d.Text = "作品评审期 2091/01/06 10:00 ~ 2091/01/11 18:00。投稿征集阶段 2090/12/20 10:00 ~ 1月2日 23:59"
	if e = a.ingest(games[0], []Document{d}); e != nil {
		t.Fatal(e)
	}
	if _, e = a.process(context.Background()); e != nil {
		t.Fatal(e)
	}
	revised, e := a.allEvents()
	if e != nil || len(revised) != 2 || revised[0].ID != list[0].ID || revised[1].ID != list[1].ID ||
		revised[0].Sequence != 0 || revised[1].Sequence != 1 {
		t.Fatal(revised, e)
	}
	d.ID = "ys-n42"
	d.Text = "前瞻节目将于2091/01/01 18:00 开始"
	d.Title = "前瞻节目"
	first := runNotice(t, a, d)
	d.Text += "。前瞻节目延期至2091/01/02 19:00。"
	moved := runNotice(t, a, d)
	if moved.ID != first.ID || moved.Start != "2091-01-02T19:00:00+08:00" {
		t.Fatal(moved)
	}
}

func TestRestartKeepsAIAndGameSettings(t *testing.T) {
	a := testApp(t)
	call(a, "PUT", "admin/config", pack(patch{Config: defaults(), Key: "not-a-real-key"}), a.admin)
	if e := a.ingest(games[0], []Document{notice()}); e != nil {
		t.Fatal(e)
	}
	if call(a, "PUT", "admin/games/ys", pack(map[string]bool{"paused": true}), a.admin).Code != 200 {
		t.Fatal("cannot pause source")
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	b := reopenStorage(t, a.dir)
	c, err := b.config()
	if err != nil || c.key != "not-a-real-key" || c.Revision != 1 || !c.CrossCheck {
		t.Fatal("lost saved AI configuration", err)
	}
	if sqlCount(t, b, "paused_games") != 1 || sqlCount(t, b, "paused_games WHERE game='ys'") != 1 || sqlCount(t, b, "doc_revisions WHERE rev=1") != 1 {
		t.Fatal("restart changed game settings or revisions")
	}
}

func TestPosterReplacedAtSameURL(t *testing.T) {
	a := testApp(t)
	d := notice()
	d.Images = []string{"https://sdk-webstatic.mihoyo.com/ann/test.png"}
	batch := []Document{d}
	tag := "first"
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "HEAD" {
			t.Fatal(r.Method)
		}
		res := reply(200, "")
		res.Header = http.Header{}
		res.Header.Set("ETag", tag)
		return res, nil
	})
	for i, next := range []string{"first", "transient", "first", "updated", "updated", "updated"} {
		tag = next
		a.db.Exec("UPDATE poster_checks SET checked=0")
		a.checkPosters(context.Background(), batch)
		if e := a.ingest(games[0], batch); e != nil {
			t.Fatal(e)
		}
		worked, e := a.process(context.Background())
		if e != nil || worked != (i == 0 || i == 4) {
			t.Fatalf("round %d: %v %v", i, worked, e)
		}
	}
	if sqlCount(t, a, "doc_revisions") != 2 {
		t.Fatal("unexpected poster revision count")
	}
}
