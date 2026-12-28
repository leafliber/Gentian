package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestManagementAPI(t *testing.T) {
	a := testApp(t)
	for _, test := range []struct{ method, path string }{
		{"GET", "admin/docs"}, {"GET", "admin/docs/ys-n9"}, {"POST", "admin/docs/ys-n9/reparse"},
		{"PUT", "admin/games/ys"}, {"POST", "admin/games/ys/sync"}, {"GET", "admin/users"}, {"PUT", "admin/users/42/notifications"},
	} {
		if got := call(a, test.method, test.path, "{}", ""); got.Code != 401 {
			t.Errorf("unguarded: %s %d", test.path, got.Code)
		}
	}
	run := func(method, path, body string, code int) string {
		t.Helper()
		w := call(a, method, "admin/"+path, body, a.admin)
		if w.Code != code {
			t.Fatalf("%s expected %d got %d %s", path, code, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	run("PUT", "games/other", `{"paused":true}`, 404)
	run("PUT", "games/ys", "{}", 400)
	run("PUT", "games/ys", `{"paused":true}`, 200)
	if !strings.Contains(run("GET", "status", "", 200), `"paused":true`) {
		t.Fatal("pause lost")
	}
	run("POST", "games/sr/sync", "{}", 200)
	select {
	case id := <-a.syncGame:
		if id != "sr" {
			t.Fatal(id)
		}
	default:
		t.Fatal("sync not queued")
	}
	run("PUT", "games/ys", `{"paused":false}`, 200)
	if _, e := a.db.Exec(`INSERT INTO accounts(id,created,email,calendar,prefs) VALUES('u1',123,'player@example.org','secret-cal','{"games":{"ys":{"types":["event"]}},"email":true}'),('u2',234,NULL,NULL,'{}');
 INSERT INTO passkeys(id,uid,body) VALUES('secret-key','u1','secret-data');
 INSERT INTO devices(id,uid,body) VALUES('secret-device','u1','secret-push');`); e != nil {
		t.Fatal(e)
	}
	run("PUT", "users/missing/notifications", `{"paused":true}`, 404)
	run("PUT", "users/u1/notifications", `{"paused":true}`, 200)
	for _, q := range []string{"?channel=paused", "?channel=email", "?channel=push", "?channel=calendar", "?q=player%40example.org"} {
		body := run("GET", "users"+q, "", 200)
		if strings.Contains(body, "secret-") || strings.Contains(body, "player@") || !strings.Contains(body, "p***@") || !strings.Contains(body, `"total":1`) || !strings.Contains(body, `"paused":true`) {
			t.Fatal(body)
		}
	}
	run("PUT", "users/u1/notifications", `{"paused":false}`, 200)
	if !strings.Contains(run("GET", "users?channel=paused", "", 200), `"total":0`) || !strings.Contains(run("GET", "status", "", 200), `"subscribers":1`) {
		t.Fatal("wrong counts")
	}
}

func TestHistoryAndJobRecovery(t *testing.T) {
	a := testApp(t)
	doc := Document{Game: "ys", ID: "ys-n300", Title: "活动公告", Text: "活动时间 2026/12/18 10:00 ~ 2026/12/28 03:59"}
	if e := a.ingest(games[0], []Document{doc}); e != nil {
		t.Fatal(e)
	}
	if ok, e := a.process(context.Background()); e != nil || !ok {
		t.Fatal(e)
	}
	detail := func() []historyItem {
		t.Helper()
		w := call(a, "GET", "admin/docs/"+doc.ID, "", a.admin)
		var res struct {
			Logs   []historyItem
			Events []Event
		}
		if e := json.Unmarshal(w.Body.Bytes(), &res); e != nil || len(res.Events) != 1 {
			t.Fatalf("lost existing data: %s", w.Body.String())
		}
		return res.Logs
	}
	logs := detail()
	if len(logs) != 2 || logs[1].State != "queued" || string(logs[0].Trace) == "null" {
		t.Fatal(logs)
	}
	if _, e := a.db.Exec("UPDATE docs SET state='processing'"); e != nil {
		t.Fatal(e)
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a = reopenStorage(t, a.dir)
	if ok, e := a.process(context.Background()); e != nil || !ok {
		t.Fatal(e)
	}
	if logs = detail(); len(logs) != 4 || logs[1].State != "queued" || !strings.Contains(logs[1].Note, "服务重启") {
		t.Fatal(logs)
	}
}

func TestPausedDispatch(t *testing.T) {
	t.Setenv("SMTP_HOST", "")
	a := testApp(t)
	doc := Document{Game: "ys", ID: "ys-n1", Title: "限时活动", Text: "活动时间 " + time.Now().In(cn).Add(time.Minute*10).Format("2006/01/02 15:04") + " ~ " + time.Now().In(cn).Add(time.Hour*3).Format("2006/01/02 15:04")}
	if e := a.ingest(games[0], []Document{doc}); e != nil {
		t.Fatal(e)
	}
	if _, e := a.process(context.Background()); e != nil {
		t.Fatal(e)
	}
	if _, e := a.db.Exec(`INSERT INTO accounts(id,email,created,prefs) VALUES ('demo','demo@example.test',unixepoch(),'{"games":{"ys":{"types":["event"],"before":15}},"email":true}');
 INSERT INTO devices(id,uid,body) VALUES('device','demo','not-configured')`); e != nil {
		t.Fatal(e)
	}
	for _, paused := range []bool{true, false} {
		if call(a, "PUT", "admin/users/demo/notifications", pack(map[string]bool{"paused": paused}), a.admin).Code != 200 {
			t.Fatal("pause failed")
		}
		a.dispatch(context.Background())
		var n int
		// With SMTP disabled, only the browser channel may claim a delivery.
		if e := a.db.QueryRow("SELECT count(*) FROM deliveries").Scan(&n); e != nil || paused && n != 0 || !paused && n != 1 {
			t.Fatalf("paused=%t, delivery jobs=%d, %v", paused, n, e)
		}
	}
}

func TestReparseAndTrace(t *testing.T) {
	a := testApp(t)
	batch, e := decodeSource(games[0], []byte(`{"data":{"list":[{"list":[{"ann_id":9}]}]}}`), []byte(`{"data":{"list":[{"ann_id":9,"title":"活动公告","content":"<p>活动时间 2026/12/18 10:00 ~ 2026/12/28 03:59</p>"}]}}`))
	if e != nil {
		t.Fatal(e)
	}
	if e = a.ingest(games[0], batch); e != nil {
		t.Fatal(e)
	}
	if ok, e := a.process(context.Background()); !ok || e != nil {
		t.Fatal(e)
	}
	path := "admin/docs/ys-n9"
	reparse := func() int { return call(a, "POST", path+"/reparse", "{}", a.admin).Code }
	if call(a, "POST", "admin/docs/missing/reparse", "{}", a.admin).Code != 404 {
		t.Fatal("missing document")
	}
	if !strings.Contains(call(a, "GET", "admin/docs?game=ys&state=rules&q=12%2F18", "", a.admin).Body.String(), `"total":1`) {
		t.Fatal("filters")
	}
	items, _ := a.allEvents()
	if len(items) != 1 {
		t.Fatal("expected one rule result")
	}
	if _, e = a.db.Exec("UPDATE docs SET seen=10"); e != nil {
		t.Fatal(e)
	}
	if call(a, "PUT", "admin/config", pack(patch{Config: defaults(), Key: "hidden-test-secret"}), a.admin).Code != 200 {
		t.Fatal("config")
	}
	if reparse() != 200 || reparse() != 409 {
		t.Fatal("duplicate manual reparse")
	}
	events, _ := a.allEvents()
	if len(events) != 1 || events[0].ID != items[0].ID {
		t.Fatal("queue dropped published item")
	}
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if reparse() != 409 {
			t.Fatal("accepted concurrent reparse")
		}
		out := `{"events":[{"title":"测试","kind":"event","start":"2026/12/18 10:00","end":"2026/12/28 03:59","evidence":"2026/12/18 10:00 ~ 2026/12/28 03:59","summary":"摘要"}]}`
		return reply(200, `{"status":"completed","usage":{"input_tokens":88,"output_tokens":55},"output":[{"type":"message","content":[{"type":"output_text","text":`+pack(out)+`}]}]}`), nil
	})
	if ok, e := a.process(context.Background()); !ok || e != nil {
		t.Fatal(e)
	}
	if ok, e := a.process(context.Background()); ok || e != nil {
		t.Fatal("duplicate run")
	}
	w := call(a, "GET", path, "", a.admin)
	var info struct {
		Info     docSummary
		Original string
		Logs     []historyItem
		Events   []Event
	}
	if e = json.Unmarshal(w.Body.Bytes(), &info); e != nil || !strings.HasPrefix(info.Original, "<p>") || info.Info.Seen != 10 || info.Info.State != "ai" || len(info.Events) != 1 || info.Events[0].ID != items[0].ID || len(info.Logs) != 4 || strings.Contains(w.Body.String(), "hidden-test-secret") {
		t.Fatalf("%v %s", e, w.Body.String())
	}
	var trace parseTrace
	if e = json.Unmarshal(info.Logs[0].Trace, &trace); e != nil || len(trace.Reads) != 1 || trace.Reads[0].Inputs != 88 || !trace.Reads[0].Candidates[0].Valid || trace.Reads[0].Candidates[0].Title != "测试" {
		t.Fatalf("bad trace %v %s", e, info.Logs[0].Trace)
	}
	if strings.Contains(call(a, "GET", "events/"+items[0].ID, "", "").Body.String(), "candidates") {
		t.Fatal("admin data leaked to public")
	}
}
