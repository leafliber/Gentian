package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func testApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("ADMIN_TOKEN", "")
	a, e := openApp(t.TempDir(), "http://localhost:8080")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}
func call(a *App, m, path, body, admin string, cookie ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(m, "/api/v1/"+path, strings.NewReader(body))
	r.Header.Set("Origin", a.origin)
	r.Header.Set("X-Gentian", "1")
	if admin != "" {
		r.Header.Set("Authorization", "Bearer "+admin)
	}
	for _, c := range cookie {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	return w
}
func TestRules(t *testing.T) {
	cases := []struct {
		title, body string
		times       []string
	}{
		{"游戏活动", "<p>〓活动时间〓 &lt;t class=&quot;t_lc&quot;&gt;2026/12/18 10:00&lt;/t&gt; ~ &lt;t&gt;2026/12/28 03:59&lt;/t&gt;</p>", []string{"2026-12-18T10:00:00+08:00|2026-12-28T03:59:00+08:00"}},
		{"活动跃迁", "联动跃迁时间为 4.8版本更新后 - 2027/02/01 03:59:00 。 限定角色返场，跃迁时间为 4.8版本更新后 - 2027/01/13 11:59:00 。", []string{"|2027-02-01T03:59:00+08:00", "|2027-01-13T11:59:00+08:00"}},
		{"更新说明", "补偿资格 2026/12/22 06:00。 〓更新时间〓 2026/12/23 06:00 开始，预计5个小时完成。", []string{"2026-12-23T06:00:00+08:00|"}},
		{"特别前瞻", "将于 1月3日 19:30 正式开启！", []string{"2027-01-03T19:30:00+08:00|"}},
		{"空公告", "", nil},
	}
	for _, c := range cases {
		events := rules(Document{Title: c.title, Text: plain(c.body), Reference: "2026-12-01"})
		if len(events) != len(c.times) {
			t.Errorf("%s: %v", c.title, events)
			continue
		}
		for i, item := range events {
			if item.Start+"|"+item.End != c.times[i] {
				t.Errorf("%s: %+v", c.title, item)
			}
		}
	}
}
func TestSample(t *testing.T) {
	dir := os.Getenv("GENTIAN_FIXTURES")
	if dir == "" {
		t.Skip("set GENTIAN_FIXTURES to replay saved official responses")
	}
	a := testApp(t)
	for _, g := range games {
		name := map[string]string{"ys": "genshin", "sr": "hsr", "zzz": "zzz"}[g.ID]
		if name == "" {
			continue
		}
		list, _ := os.ReadFile(dir + "/" + name + "List.json")
		body, _ := os.ReadFile(dir + "/" + name + "Content.json")
		batch, e := decodeSource(g, list, body)
		if e != nil {
			t.Fatal(e)
		}
		if e = a.ingest(g, batch); e != nil {
			t.Fatal(e)
		}
		for {
			ok, e := a.process(context.Background())
			if e != nil {
				t.Fatal(e)
			}
			if !ok {
				break
			}
		}
		if e = a.ingest(g, batch); e != nil {
			t.Fatal(e)
		}
		if ok, e := a.process(context.Background()); ok || e != nil {
			t.Fatal("unchanged source re-queued")
		}
		evs, _ := fetchEvents(a.db, "WHERE doc LIKE ?", g.ID+"-%")
		t.Log(g.Name, len(batch), "documents", len(evs), "events")
		for _, ev := range evs {
			if ev.Doc == "sr-p1433" || ev.Doc == "ys-n22044" || ev.Doc == "zzz-p284" {
				t.Log(ev.Doc, ev.Title, ev.Start, ev.End)
			}
		}
	}
}
func TestAdmin(t *testing.T) {
	a := testApp(t)
	if call(a, "GET", "admin/status", "", "").Code != 401 {
		t.Fatal("unprotected admin")
	}
	if call(a, "GET", "me", "", "").Code != 200 || call(a, "GET", "events", "", "").Body.String() != "[]\n" {
		t.Fatal("public access")
	}
	v := patch{Config: defaults(), Key: "test-api-key-only"}
	w := call(a, "PUT", "admin/config", pack(v), a.admin)
	if w.Code != 200 || strings.Contains(w.Body.String(), v.Key) {
		t.Fatalf("config %d", w.Code)
	}
	c, e := a.config()
	if e != nil || c.key != v.Key {
		t.Fatal("read encrypted secret")
	}
	if strings.Contains(call(a, "GET", "admin/status", "", a.admin).Body.String(), v.Key) {
		t.Fatal("leaked key")
	}
	next := patch{Config: c}
	next.Endpoint = "https://second.example/v1"
	if call(a, "PUT", "admin/config", pack(next), a.admin).Code != 400 {
		t.Fatal("reused key across endpoints")
	}
	if call(a, "PUT", "admin/config", pack(v), a.admin).Code != 400 {
		t.Fatal("ignored stale revision")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(code int, s string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(s))}
}
func TestAIFirstAndRetry(t *testing.T) {
	a := testApp(t)
	cfg := defaults()
	cfg.Daily = 3
	cfg.VerifyImages = false
	call(a, "PUT", "admin/config", pack(patch{Config: cfg, Key: "example"}), a.admin)
	d := Document{ID: "ys-n1", Game: "ys", Text: "活动时间 2026/12/18 10:00 ~ 2026/12/28 03:59", Title: "活动", Images: []string{"https://sdk-webstatic.mihoyo.com/ann/test.png"}}
	img := Document{ID: "ys-p2", Game: "ys", Title: "海报", Images: d.Images}
	if e := a.ingest(games[0], []Document{d, img}); e != nil {
		t.Fatal(e)
	}
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) { return reply(200, "\x89PNG\r\n\x1a\n"), nil })
	calls := 0
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		b, _ := io.ReadAll(r.Body)
		raw := string(b)
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer example" || !strings.Contains(raw, "data:image/png;base64,") || !strings.Contains(raw, `"type":"json_schema"`) || !strings.Contains(raw, `"store":false`) {
			t.Fatal("incorrect Responses payload")
		}
		if calls == 1 && !strings.Contains(raw, "海报") {
			t.Fatal("image priority")
		}
		if calls == 2 {
			return reply(429, ""), nil
		}
		result := `{"events":[{"title":"AI 活动","kind":"event","start":"2026/12/18 10:00","end":"2026/12/28 03:59","summary":"测试","evidence":"2026/12/18 10:00 ~ 2026/12/28 03:59"}]}`
		return reply(200, `{"status":"completed","output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":`+pack(result)+`}]}]}`), nil
	})
	process := func() {
		ok, e := a.process(context.Background())
		if !ok || e != nil {
			t.Fatal(e)
		}
	}
	process()
	process()
	es, _ := fetchEvents(a.db, "WHERE doc=?", img.ID)
	if len(es) != 1 || !es[0].Tentative {
		t.Fatal("unverified poster")
	}
	es, _ = fetchEvents(a.db, "WHERE doc=?", d.ID)
	if len(es) != 1 || es[0].Method != "rules" {
		t.Fatal("missing fallback")
	}
	uid := es[0].ID
	if a.cooldownUntil <= now() {
		t.Fatal("rate limit did not pause service requests")
	}
	a.cooldownUntil = 0
	if _, err := a.db.Exec("UPDATE docs SET retry=0 WHERE state='retry'"); err != nil {
		t.Fatal(err)
	}
	process()
	es, _ = fetchEvents(a.db, "WHERE doc=?", d.ID)
	if len(es) != 1 || es[0].ID != uid || es[0].Method != "ai" || es[0].Tentative {
		t.Fatalf("retry did not reconcile: %+v", es)
	}
	if a.reserve(3) {
		t.Fatal("budget exceeded")
	}
	if _, ok := validateSuggestion(d, suggestion{Title: "错误", Kind: "event", Start: "2027/01/01", Evidence: d.Text}, false); ok {
		t.Fatal("accepted invented date")
	}
}
func TestAccountsAndCalendar(t *testing.T) {
	a := testApp(t)
	defer func() {
		if t.Failed() {
			t.Log("account flow")
		}
	}()
	if call(a, "PUT", "me/subscriptions", "{}", "").Code != 401 {
		t.Fatal("guest wrote prefs")
	}
	if w := call(a, "POST", "auth/passkeys/register/options", "{}", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "publicKey") {
		t.Fatal(w.Body.String())
	}
	raw := token()
	id := digest(raw)
	_, e := a.db.Exec("INSERT INTO challenges VALUES(?,'email','','test@example.com',?,?,0)", id, a.codeMAC(id, "123456"), now()+60)
	if e != nil {
		t.Fatal(e)
	}
	c := &http.Cookie{Name: "gt_challenge", Value: raw}
	login := func() *httptest.ResponseRecorder {
		return call(a, "POST", "auth/email/verify", `{"code":"123456"}`, "", c)
	}
	w := login()
	if w.Code != 200 || login().Code != 400 {
		t.Fatal("OTP must be single-use")
	}
	cookie := w.Result().Cookies()[0]
	if call(a, "DELETE", "me/email", "", "", cookie).Code != 409 {
		t.Fatal("removed last method")
	}
	rule := Rule{Types: []string{"event"}, Before: 60, Last: 1440}
	v := map[string]any{"prefs": Prefs{Games: map[string]Rule{"ys": rule}}, "revision": 0}
	if call(a, "PUT", "me/subscriptions", pack(v), "", cookie).Code != 200 || call(a, "PUT", "me/subscriptions", pack(v), "", cookie).Code != 409 {
		t.Fatal("prefs compare-and-swap")
	}
	other := token()
	if _, e = a.db.Exec("INSERT INTO accounts(id,created) VALUES('second',?)", now()); e != nil {
		t.Fatal(e)
	}
	if _, e = a.db.Exec("INSERT INTO sessions VALUES(?,'second',?,?)", digest(other), now()+60, now()); e != nil {
		t.Fatal(e)
	}
	otherCookie := &http.Cookie{Name: "gt_session", Value: other}
	if got := call(a, "GET", "me", "", "", otherCookie).Body.String(); strings.Contains(got, "test@example.com") || strings.Contains(got, "\"ys\"") {
		t.Fatal("account data leaked")
	}
	if call(a, "POST", "me/calendars", "{}", "", cookie).Code != 200 {
		t.Fatal("calendar")
	}
	var res struct{ Calendar string }
	json.Unmarshal(call(a, "GET", "me", "", "", cookie).Body.Bytes(), &res)
	if res.Calendar == "" {
		t.Fatal("no calendar URL")
	}
	get := func() int {
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", res.Calendar, nil))
		return w.Code
	}
	if get() != 200 {
		t.Fatal("cannot access private calendar")
	}
	call(a, "DELETE", "me/calendars", "", "", cookie)
	if get() != 404 {
		t.Fatal("revocation")
	}
	call(a, "POST", "auth/logout", "", "", cookie)
	if call(a, "PUT", "me/subscriptions", pack(v), "", cookie).Code != 401 {
		t.Fatal("logout")
	}
}
func TestReminders(t *testing.T) {
	at := time.Now()
	ev := Event{Game: "sr", Title: "测试\n日历", ID: "sr1", Kind: "event", End: at.Add(time.Hour).Format(time.RFC3339)}
	r := Rule{Types: []string{"event"}, Last: 60}
	p := Prefs{Games: map[string]Rule{"sr": r}}
	if len(reminders(ev, r, at)) != 1 || !strings.Contains(calendarBody([]Event{ev}, p, ""), "UID:sr1@") {
		t.Fatal("missing cutoff")
	}
	ev.Tentative = true
	if len(reminders(ev, r, at)) != 0 || strings.Contains(calendarBody([]Event{ev}, p, ""), "BEGIN:VEVENT") {
		t.Fatal("uncertain time published")
	}
}
