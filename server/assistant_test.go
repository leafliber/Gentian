package main

import (
	"encoding/json"
	"golang.org/x/oauth2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type assistantFixture struct {
	t                                           *testing.T
	a                                           *App
	owner, other                                *http.Cookie
	client, callback, verifier, access, refresh string
}

func (f *assistantFixture) remote(path, body, access string, want int) map[string]any {
	f.t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if path == "/oauth/token" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if path == "/mcp" {
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		if access != "" {
			r.Header.Set("Authorization", "Bearer "+access)
		}
	}
	w := httptest.NewRecorder()
	f.a.handler().ServeHTTP(w, r)
	if w.Code != want {
		f.t.Fatal(path, w.Code, w.Body.String())
	}
	if want == 401 && path == "/mcp" && !strings.Contains(w.Header().Get("WWW-Authenticate"), "oauth-protected-resource/mcp") {
		f.t.Fatal("metadata discovery absent")
	}
	var result map[string]any
	if want < 300 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
		f.t.Fatal(w.Body.String())
	}
	return result
}
func (f *assistantFixture) site(path string, body any, want int) map[string]any {
	f.t.Helper()
	w := call(f.a, "POST", "me/"+path, pack(body), "", f.owner)
	if w.Code != want {
		f.t.Fatal(path, w.Code, w.Body.String())
	}
	var result map[string]any
	json.Unmarshal(w.Body.Bytes(), &result)
	return result
}
func newAssistantFixture(t *testing.T, write bool, extras ...string) *assistantFixture {
	t.Helper()
	a := testApp(t)
	f := &assistantFixture{a: a, t: t, verifier: oauth2.GenerateVerifier(), callback: "http://127.0.0.1:9000/callback"}
	p := Prefs{Games: map[string]Rule{"ys": {Types: []string{"event"}, Tasks: map[string]string{"daily": ""}}, "ak": {Types: []string{}, Tasks: map[string]string{"weekly": "6@11:42"}}}}
	f.owner = testPlayer(t, a, "alice", p)
	f.other = testPlayer(t, a, "bob", p)
	f.remote("/mcp", "{}", "", 401)
	f.remote("/oauth/register", pack(clientInfo{Name: "Bad", Redirects: []string{"https://bogus.example/cb"}}), "", 400)
	registered := f.remote("/oauth/register", pack(clientInfo{Name: "Test", Redirects: []string{f.callback}}), "", 201)
	f.client = registered["client_id"].(string)
	q := url.Values{"state": {"test"}, "response_type": {"code"}, "redirect_uri": {f.callback}, "resource": {a.origin + "/mcp"}, "code_challenge_method": {"S256"}, "code_challenge": {oauth2.S256ChallengeFromVerifier(f.verifier)}, "client_id": {f.client}, "scope": {scopeString(write, extras...)}}
	review := func(expected int) map[string]any {
		return f.site("assistants/review", map[string]string{"query": q.Encode()}, expected)
	}
	q.Set("redirect_uri", f.callback+"-other")
	review(400)
	q.Set("redirect_uri", f.callback)
	q.Set("resource", "https://other.example/mcp")
	review(400)
	q.Set("resource", a.origin+"/mcp")
	q.Set("code_challenge_method", "plain")
	review(400)
	q.Set("code_challenge_method", "S256")
	reviewed := review(200)
	if len(reviewed["writes"].([]any)) != len(extras) {
		t.Fatal(reviewed)
	}
	ref := reviewed["request"]
	c := map[string]any{"request": ref, "games": []string{"ys"}, "writable": true, "approve": true}
	c["writes"] = []string{writeScope}
	f.site("assistants/consent", c, 400)
	if len(extras) == 0 {
		c["writes"] = []string{codeScope}
		f.site("assistants/consent", c, 400)
	}
	c["writes"] = extras
	if !write {
		f.site("assistants/consent", c, 400)
		c["writable"] = false
	}
	if call(a, "POST", "me/assistants/consent", pack(c), "", f.other).Code != 409 {
		t.Fatal("cross-account consent")
	}
	loc := f.site("assistants/consent", c, 200)["location"].(string)
	f.site("assistants/consent", c, 409)
	u, _ := url.Parse(loc)
	if u.Query().Get("state") != "test" || u.Query().Get("iss") != a.origin {
		t.Fatal("oauth state")
	}
	data := url.Values{"grant_type": {"authorization_code"}, "client_id": {f.client}, "redirect_uri": {f.callback}, "code": {u.Query().Get("code")}, "code_verifier": {oauth2.GenerateVerifier()}}
	f.remote("/oauth/token", data.Encode(), "", 400)
	data.Set("code_verifier", f.verifier)
	issued := f.remote("/oauth/token", data.Encode(), "", 200)
	f.remote("/oauth/token", data.Encode(), "", 400)
	f.access = issued["access_token"].(string)
	f.refresh = issued["refresh_token"].(string)
	if issued["scope"] != scopeString(write, extras...) {
		t.Fatal("scope mismatch")
	}
	return f
}
func (f *assistantFixture) tool(name string, args any, fail bool) map[string]any {
	f.t.Helper()
	data := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}
	r := f.remote("/mcp", pack(data), f.access, 200)
	result, ok := r["result"].(map[string]any)
	if !ok || (result["isError"] == true) != fail {
		f.t.Fatalf("tool %s: %s", name, pack(r))
	}
	if fail {
		return nil
	}
	out, ok := result["structuredContent"].(map[string]any)
	if !ok {
		f.t.Fatalf("no structured result: %s", pack(result))
	}
	return out
}
func (f *assistantFixture) draft(game string) string {
	f.t.Helper()
	result := f.tool("preview_subscription", map[string]any{"game": game, "task": "weekly", "reminder": "0@18:00", "enable": true}, false)
	if game == "ak" && (result["before"] != nil || strings.Contains(pack(result), "11:42")) {
		f.t.Fatal("ungranted subscription disclosed")
	}
	u, _ := url.Parse(result["url"].(string))
	return "drafts/" + u.Query().Get("id")
}
func (f *assistantFixture) checkConnection(cookie *http.Cookie, want bool) {
	f.t.Helper()
	w := call(f.a, "GET", "me", "", "", cookie)
	var account map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &account) != nil || account["assistantConnected"] != want {
		f.t.Fatalf("assistantConnected = %v, want %v (HTTP %d)", account["assistantConnected"], want, w.Code)
	}
}

func TestAssistantConnectionOnAccount(t *testing.T) {
	f := newAssistantFixture(t, false)
	f.checkConnection(f.owner, false) // Authorized, still waiting for the first query.
	f.tool("list_subscriptions", struct{}{}, false)
	f.checkConnection(f.owner, true)
	f.checkConnection(f.other, false)
	guest := call(f.a, "GET", "me", "", "")
	if guest.Code != 200 || strings.Contains(guest.Body.String(), "assistantConnected") {
		t.Fatal("guest profile should omit assistant connection status")
	}
	storageExec(t, f.a.db, "UPDATE assistant_grants SET audience='https://other.example/mcp'")
	f.checkConnection(f.owner, false)
	list := call(f.a, "GET", "me/assistants", "", "", f.owner)
	var grants []assistantGrant
	if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &grants) != nil || len(grants) != 1 || !grants[0].OtherSite {
		t.Fatal("a grant for another site should remain visible for revocation without counting as a connection")
	}
	storageExec(t, f.a.db, "UPDATE assistant_grants SET audience=?, expires=?", f.a.origin+"/mcp", now())
	f.checkConnection(f.owner, false)
}

func TestAssistantToolsAndRevocation(t *testing.T) {
	f := newAssistantFixture(t, true)
	info := f.tool("list_subscriptions", struct{}{}, false)
	if strings.Contains(pack(info), "11:42") || strings.Contains(pack(info), "alice") || info["canComplete"] != true {
		t.Fatal(info)
	}
	f.tool("list_schedule", map[string]any{"game": "ak"}, true)
	f.tool("list_schedule", map[string]any{"game": "ys"}, false)
	b := f.tool("get_briefing", struct{}{}, false)
	if strings.Contains(pack(b), "周常任务") || strings.Contains(pack(b), "example.org") {
		t.Fatal("scope leak")
	}
	tasks := b["tasks"].([]any)
	if len(tasks) != 1 {
		t.Fatal(b)
	}
	id := tasks[0].(map[string]any)["id"]
	req := map[string]any{"instance": id, "version": 0, "done": true}
	f.tool("set_completion", req, false)
	f.tool("set_completion", req, false)
	req["done"] = false
	f.tool("set_completion", req, true)
	req["version"] = 1
	f.tool("set_completion", req, false)
	req["instance"] = "ak-weekly-unknown"
	f.tool("set_completion", req, true)
	d := f.draft("ys")
	raw := call(f.a, "GET", "me/assistants", "", "", f.owner).Body.String()
	if strings.Contains(raw, f.access) || strings.Contains(raw, f.refresh) || strings.Contains(raw, "alice") {
		t.Fatal("tokens disclosed")
	}
	var list []assistantGrant
	if json.Unmarshal([]byte(raw), &list) != nil || len(list) != 1 || list[0].Action != "preview_subscription" {
		t.Fatal(raw)
	}
	if call(f.a, "DELETE", "me/assistants/"+list[0].ID, "", "", f.owner).Code != 200 {
		t.Fatal("disconnect")
	}
	f.checkConnection(f.owner, false)
	f.remote("/mcp", "{}", f.access, 401)
	f.site(d, map[string]any{"approve": true}, 404)
}
func TestAssistantDraftOnceAndConflicts(t *testing.T) {
	f := newAssistantFixture(t, false)
	f.tool("set_completion", map[string]any{"instance": "ys", "done": true, "version": 0}, true)
	first, second := f.draft("ys"), f.draft("ak")
	raw := strings.TrimPrefix(first, "drafts/")
	if sqlCount(t, f.a, "assistant_drafts WHERE token_hash=?", digest(raw)) != 1 ||
		sqlCount(t, f.a, "assistant_drafts WHERE token_hash=?", raw) != 0 {
		t.Fatal("draft identifier was not digested")
	}
	if call(f.a, "GET", "me/drafts/"+digest(raw), "", "", f.owner).Code != 404 {
		t.Fatal("a stored digest must not work as a confirmation link")
	}
	ok := map[string]any{"approve": true}
	for range 2 {
		if call(f.a, "GET", "me/"+first, "", "", f.owner).Code != 200 || call(f.a, "GET", "me/"+first, "", "", f.other).Code != 404 {
			t.Fatal("owner mismatch")
		}
	}
	_, rev, _ := accountPrefs(f.a.db, "alice")
	if rev != 0 {
		t.Fatal("GET submitted draft")
	}
	f.site(first, ok, 200)
	f.site(first, ok, 404)
	f.site(second, ok, 409)
	p, rev, _ := accountPrefs(f.a.db, "alice")
	if rev != 1 || p.Games["ys"].Tasks["weekly"] != "0@18:00" || p.Games["ak"].Tasks["weekly"] != "6@11:42" {
		t.Fatal("unexpected update", p)
	}
	f.site(f.draft("ys"), map[string]any{"approve": true, "reminder": ""}, 200)
	p, rev, _ = accountPrefs(f.a.db, "alice")
	if v, ok := p.Games["ys"].Tasks["weekly"]; !ok || v != "" || rev != 2 {
		t.Fatal("explicit default must clear the custom clock", p)
	}
	d := f.draft("ak")
	f.site(d, map[string]any{"approve": false}, 200)
	f.site(d, ok, 404)
	d = f.draft("ak")
	storageExec(t, f.a.db, "UPDATE assistant_drafts SET expires=0")
	f.site(d, ok, 404)
	d = f.draft("ak")
	f.site(d, ok, 200)
	f.tool("list_schedule", map[string]any{"game": "ak"}, true)
}
func TestAssistantRefreshFamilyAndCSRF(t *testing.T) {
	f := newAssistantFixture(t, false)
	v := url.Values{"grant_type": {"refresh_token"}, "client_id": {f.client}, "refresh_token": {f.refresh}}
	renewed := f.remote("/oauth/token", v.Encode(), "", 200)
	f.remote("/mcp", "{}", f.access, 401)
	f.access = renewed["access_token"].(string)
	f.tool("get_briefing", struct{}{}, false)
	f.remote("/oauth/token", v.Encode(), "", 400)
	f.remote("/mcp", "{}", f.access, 401)
	for _, path := range []string{"/api/v1/me/assistants/consent", "/oauth/register", "/mcp", "/oauth/token"} {
		req := httptest.NewRequest("POST", path, nil)
		req.Header.Set("Origin", "https://elsewhere.example")
		w := httptest.NewRecorder()
		f.a.handler().ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
}
