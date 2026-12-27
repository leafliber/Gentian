package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestRevisionsAndCancellation(t *testing.T) {
	a := testApp(t)
	d := Document{ID: "ys-n42", Game: "ys", Title: "测试活动", Text: "活动时间：2027/01/02 10:00 ~ 2027/01/04 18:00"}
	run := func() Event {
		t.Helper()
		if e := a.ingest(games[0], []Document{d}); e != nil {
			t.Fatal(e)
		}
		if did, e := a.process(context.Background()); !did || e != nil {
			t.Fatal(e)
		}
		list, e := a.allEvents()
		if e != nil || len(list) != 1 {
			t.Fatalf("bad event list %v %v", list, e)
		}
		return list[0]
	}
	first := run()
	d.Text = strings.Replace(d.Text, "01/04", "01/06", 1)
	second := run()
	if second.ID != first.ID || second.Sequence != first.Sequence+1 || first.End == second.End {
		t.Fatal("unstable calendar identity")
	}
	d.Title = "测试活动取消公告"
	last := run()
	if !last.Cancelled || last.ID != first.ID {
		t.Fatal("cancellation not reconciled")
	}
	p := Prefs{Games: map[string]Rule{"ys": {Types: []string{"event"}}}}
	if !strings.Contains(calendarBody([]Event{last}, p, ""), "STATUS:CANCELLED") {
		t.Fatal("no calendar tombstone")
	}
}
func TestPersistenceAndPendingJobs(t *testing.T) {
	t.Setenv("ADMIN_TOKEN", "")
	dir := t.TempDir()
	a, e := openApp(dir, "http://localhost:8080")
	if e != nil {
		t.Fatal(e)
	}
	p := patch{Config: defaults(), Key: "test-token-no-network"}
	p.Enabled = false
	if call(a, "PUT", "admin/config", pack(p), a.admin).Code != 200 {
		t.Fatal("save")
	}
	d := Document{ID: "ys-n1", Game: "ys", Title: "测试活动", Text: "活动时间：2027/01/02 10:00 ~ 2027/01/04 18:00"}
	if e = a.ingest(games[0], []Document{d}); e != nil {
		t.Fatal(e)
	}
	if e = a.db.Close(); e != nil {
		t.Fatal(e)
	}
	reopened, e := openApp(dir, a.origin)
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.db.Close()
	c, e := reopened.config()
	if e != nil || c.key != p.Key || c.Enabled || a.admin != reopened.admin || a.vapidPub != reopened.vapidPub {
		t.Fatal("lost settings after restart")
	}
	if did, e := reopened.process(context.Background()); !did || e != nil {
		t.Fatal(e)
	}
	events, e := reopened.allEvents()
	if e != nil || len(events) != 1 {
		t.Fatal("pending job did not resume")
	}
}
func TestConfigRequeuesLargeBatch(t *testing.T) {
	a := testApp(t)
	// The pragma must survive a connection replacement, not just openApp.
	a.db.SetMaxIdleConns(0)
	var store int
	if err := a.db.QueryRow("PRAGMA temp_store").Scan(&store); err != nil || store != 2 {
		t.Fatalf("expected in-memory temporary storage, got %d (%v)", store, err)
	}
	a.db.SetMaxIdleConns(1)
	batch := make([]Document, 85)
	for i := range batch {
		batch[i] = Document{ID: fmt.Sprintf("ys-n%d", i), Game: "ys", Title: "测试公告", Text: strings.Repeat("公告正文", 300)}
	}
	if err := a.ingest(games[0], batch); err != nil {
		t.Fatal(err)
	}
	for range batch {
		if ok, err := a.process(context.Background()); err != nil || !ok {
			t.Fatalf("parse: %v", err)
		}
	}
	p := patch{Config: defaults(), Key: "test-only"}
	p.Daily = 200
	p.Timeout = 90
	if w := call(a, "PUT", "admin/config", pack(p), a.admin); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM docs WHERE state='queued'").Scan(&n); err != nil || n != len(batch) {
		t.Fatalf("queued %d, error %v", n, err)
	}
	if c, err := a.config(); err != nil || c.Revision != 1 || c.key != p.Key || c.Daily != 200 || c.Timeout != 90 {
		t.Fatalf("configuration not committed: %v", err)
	}
}

func TestUnavailableBatch(t *testing.T) {
	a := testApp(t)
	c := patch{Config: defaults(), Key: "test-token"}
	call(a, "PUT", "admin/config", pack(c), a.admin)
	calls := 0
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) { calls++; return reply(503, ""), nil })
	d := Document{ID: "ys-n20", Game: "ys", Title: "测试活动", Text: "活动时间：2027/01/02 10:00 ~ 2027/01/04 18:00"}
	other := d
	other.ID = "ys-n21"
	other.Title = "第二个测试活动"
	if err := a.ingest(games[0], []Document{d, other}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if ok, e := a.process(context.Background()); !ok || e != nil {
			t.Fatal(e)
		}
	}
	events, _ := a.allEvents()
	if calls != 1 || len(events) != 2 {
		t.Fatalf("calls=%d, events=%d", calls, len(events))
	}
	var cfg struct{ Counts map[string]int }
	json.Unmarshal(call(a, "GET", "admin/status", "", a.admin).Body.Bytes(), &cfg)
	if cfg.Counts["retry"] != 2 {
		t.Fatal("retry not scheduled")
	}
}
