package main

import (
	"database/sql"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSubscriptionQueryUpgrade(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	storageExec(t, db, "PRAGMA foreign_keys=ON")
	for _, step := range migrations[:7] {
		storageExec(t, db, step)
	}
	storageExec(t, db, `PRAGMA user_version=7;
 INSERT INTO accounts(id,email,rev,prefs) VALUES
 ('u','u@example.org',42,'{"email":true,"completed":{"event":true}}'),
 ('off','off@example.org',1,'{"email":false}'), ('bad','bad@example.org',0,'{'),
 ('paused','paused@example.org',0,'{"email":true}'), ('no-mail',NULL,0,'{"email":true}');
 INSERT INTO paused_notifications VALUES('paused');
 INSERT INTO task_progress VALUES('u','today',1,2,3,4);
 INSERT INTO docs(id,game,hash,body) VALUES('a','ys','h','{}'),('b','ys','h','{}'),('c','ys','h','{}');
 INSERT INTO cycle_scans SELECT id,hash,1,0,0,'rules',CASE id WHEN 'a' THEN 'null' WHEN 'b' THEN '[]' ELSE '[{}]' END FROM docs;`)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = upgradeSchema(tx, migrations); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = checkDatabase(db); err != nil {
		t.Fatal(err)
	}
	p, rev, err := accountPrefs(db, "u")
	if err != nil || rev != 42 || !p.Completed["event"] || !p.Email {
		t.Fatal("account changed", rev, err)
	}
	got, err := targets(db)
	if err != nil || len(got) != 1 || got[0].uid != "u" {
		t.Fatal("wrong email recipients", got, err)
	}
	storageExec(t, db, `UPDATE accounts SET prefs='{"email":false}' WHERE id='u'`)
	if got, err = targets(db); err != nil || len(got) != 0 {
		t.Fatal("email opt-out did not take effect", got, err)
	}
	list, err := withProgress(db, "u", []occurrence{{ID: "today", Start: 1, End: 4}})
	if err != nil || !list[0].Done || list[0].Version != 2 {
		t.Fatal("missing task progress", list, err)
	}
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM (" + cycleRulesSQL + ")").Scan(&count); err != nil || count != 1 {
		t.Fatal("included empty cycle scans", count, err)
	}

	// Assert indexed access paths, not machine-specific wall-clock times.
	for _, check := range []struct {
		sql, uses string
		args      []any
	}{
		{pruneChangesSQL, "SEARCH d USING", []any{0}},
		{pruneCodeJobsSQL, "SEARCH d USING", []any{0}},
		{taskProgressSQL, "uid=? AND instance=?", []any{"u", `["today"]`}},
		{cycleRulesSQL, "cycle_rules_present", nil},
		{recipients, "email_subscribers", nil},
		{"DELETE FROM deliveries WHERE ts<?", "deliveries_expiry", []any{0}},
		{"DELETE FROM subscription_changes WHERE event=?", "change_by_event", []any{"e"}},
	} {
		rows, err := db.Query("EXPLAIN QUERY PLAN "+check.sql, check.args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, aux int
			var op string
			if err = rows.Scan(&id, &parent, &aux, &op); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			plan = append(plan, op)
		}
		rows.Close()
		if rows.Err() != nil || !strings.Contains(strings.Join(plan, "\n"), check.uses) {
			t.Errorf("expected %q, got %v (%v)", check.uses, plan, rows.Err())
		}
	}
}

func TestQueueCleanupKeepsPendingDeliveries(t *testing.T) {
	db := testApp(t).db
	storageExec(t, db, `INSERT INTO accounts(id) VALUES('u');
 INSERT INTO docs(id,game,hash,body) VALUES('doc','ys','h','{}');
 INSERT INTO events(id,doc,body) VALUES('e','doc','{}');
 INSERT INTO code_drops VALUES('drop','ys',0,'{}');
 INSERT INTO deliveries(id,attempts,done) VALUES('sent',1,1),('retry',2,0),('exhausted',3,0);`)
	for _, id := range []string{"expired", "sent", "retry", "new", "exhausted", "boundary"} {
		at := 11
		if id == "expired" {
			at = 9
		} else if id == "boundary" {
			at = 10
		}
		storageExec(t, db, `INSERT INTO change_outbox VALUES('e','u',?,'dest',?,'{}','{}',?)`, id, at, id)
		storageExec(t, db, `INSERT INTO code_jobs VALUES(?,'u','email','drop',?,0,'[]')`, id, at)
	}
	storageExec(t, db, pruneChangesSQL, 10)
	storageExec(t, db, pruneCodeJobsSQL, 10)
	for query, want := range map[string]string{
		"SELECT group_concat(delivery,',' ORDER BY delivery) FROM change_outbox": "boundary,new,retry",
		"SELECT group_concat(id,',' ORDER BY id) FROM code_jobs":                 "boundary,exhausted,new,retry",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Error(got, want, err)
		}
	}
}

func TestPostponedResetKeepsCompletion(t *testing.T) {
	a := testApp(t)
	p := Prefs{Games: map[string]Rule{"ys": {Tasks: map[string]string{"daily": "05:00"}}}}
	testPlayer(t, a, "u", p)
	book, err := readCycles(a.db)
	if err != nil {
		t.Fatal(err)
	}
	at := taskTime("2027-01-04 05:01")
	oldEnd := taskTime("2027-01-04 04:00")
	before := book.instances(p, oldEnd.Add(-time.Second), oldEnd)
	if len(before) != 1 || before[0].End != oldEnd.Unix() {
		t.Fatal(before)
	}
	storageExec(t, a.db, "INSERT INTO task_progress VALUES('u',?,1,3,?,?)", before[0].ID, before[0].Start, before[0].End)
	// The reset changes from 04:00 to 06:00, after completion was saved.
	book["ys/daily"] = append(book["ys/daily"], cycleSpec{Game: "ys", ID: "daily", Days: 1, Clock: "06:00", From: dayIn(at, cn).Unix()})
	list, err := book.occurrences(a.db, "u", p, at, at.Add(time.Second))
	if err != nil || len(list) != 1 || list[0].ID != before[0].ID || !list[0].Done || list[0].Version != 3 || list[0].Remind != at.Add(-time.Minute).Unix() {
		t.Fatal("lost completion after reset changed", list, err)
	}
	if len(a.taskBatches(book, target{uid: "u", prefs: p}, at)) != 0 {
		t.Fatal("notifying again after a reset change")
	}
}

func TestDispatchPrefilterMatchesAllowedReminders(t *testing.T) {
	edge := time.Date(2027, 1, 9, 5, 0, 0, 0, time.UTC)
	date := edge.Format(time.RFC3339)
	for _, ev := range []Event{{Start: date}, {End: date}, {Start: date, End: date}, {Start: date, Tentative: true}, {End: date, Cancelled: true}, {End: "2027-01-09"}} {
		for _, offset := range []int{15, 60, 1440} {
			for _, elapsed := range []int{-1, 0, 599, 600} {
				at := edge.Add(-time.Duration(offset)*time.Minute + time.Duration(elapsed)*time.Second)
				want := false
				for _, before := range startOffsets {
					for _, last := range endOffsets {
						want = want || len(reminders(ev, Rule{Before: before, Last: last}, at)) > 0
					}
				}
				if mayRemind(ev, at) != want {
					t.Fatalf("prefilter disagrees for %+v at %v", ev, at)
				}
			}
		}
	}
}

func TestDeadlineCompletionConcurrentSaveAndUndo(t *testing.T) {
	a := testApp(t)
	ev := Event{Game: "sr", ID: "sr-end", Kind: "event", End: time.Now().Add(time.Hour).Format(time.RFC3339)}
	p := Prefs{Games: map[string]Rule{"sr": {Types: []string{"event"}, Last: 60}}, CalendarAlarms: true}
	cookie := testPlayer(t, a, "u", p)
	check := func(revision int, done bool) {
		t.Helper()
		state, rev, err := accountPrefs(a.db, "u")
		r, matched := state.match(ev)
		if err != nil || rev != revision || !matched || r.Last != 60 || len(state.Overrides) != 0 || state.completed(ev) != done || followsChange(state, ev) == done || state.wantsChange(ev) == done {
			t.Fatal("completion changed subscription or delivery", state, rev, err)
		}
		ics := calendarBody([]Event{ev}, state, a.origin)
		if !strings.Contains(ics, "BEGIN:VEVENT") || strings.Contains(ics, "BEGIN:VALARM") == done {
			t.Fatal(ics)
		}
	}
	check(0, false)
	save := func(body string) int { return call(a, "PUT", "me/subscriptions", body, "", cookie).Code }
	p.Completed = map[string]bool{ev.ID: true}
	body := pack(map[string]any{"revision": 0, "prefs": p})
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- save(body) }()
	}
	codes := []int{<-results, <-results}
	slices.Sort(codes)
	if !slices.Equal(codes, []int{http.StatusOK, http.StatusConflict}) {
		t.Fatal(codes)
	}
	check(1, true)
	p.Completed = nil
	if save(pack(map[string]any{"revision": 1, "prefs": p})) != http.StatusOK {
		t.Fatal("undo failed")
	}
	check(2, false)
}
