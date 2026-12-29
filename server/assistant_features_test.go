package main

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAssistantOldGrantsStayLimited(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, sql := range migrations[:6] {
		storageExec(t, db, sql)
	}
	storageExec(t, db, "PRAGMA user_version=6")
	storageExec(t, db, "INSERT INTO accounts(id,created) VALUES('alice',1)")
	storageExec(t, db, "INSERT INTO assistant_clients VALUES('test','test','[]','none','',1)")
	storageExec(t, db, "INSERT INTO assistant_grants(id,uid,client,audience,games,writable,created,expires) VALUES('grant','alice','test','test','[]',1,0,9999999999)")
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err = upgradeSchema(tx, migrations); err != nil {
		t.Fatal(err)
	}
	var writes string
	var write bool
	if err = tx.QueryRow("SELECT writable,writes FROM assistant_grants").Scan(&write, &writes); err != nil || !write || writes != "" {
		t.Fatal("upgrade changed scopes", write, writes, err)
	}
	tx.Rollback()
	f := newAssistantFixture(t, true)
	f.tool("set_event_completion", toolResult{"id": "event", "done": true, "sequence": 0, "revision": 0}, true)
	f.tool("set_code_marks", toolResult{"drop": "test", "ids": []string{"id"}, "done": true, "revision": 0}, true)
	f.tool("set_changes_seen", toolResult{"ids": []int{1}}, true)
	req := url.Values{"grant_type": {"refresh_token"}, "client_id": {f.client}, "refresh_token": {f.refresh}, "scope": {readScope + " " + codeScope}}
	f.remote("/oauth/token", req.Encode(), "", 400)
	req.Del("scope")
	renewed := f.remote("/oauth/token", req.Encode(), "", 200)
	if renewed["scope"] != scopeString(true) {
		t.Fatal("scope elevation")
	}
}

func addBriefEvent(t *testing.T, f *assistantFixture, id, game, title string, end time.Time) Event {
	ev := Event{ID: id, Doc: id + "-doc", Game: game, Title: title, Kind: "event", Start: end.Add(-48 * time.Hour).Format(time.RFC3339), End: end.Format(time.RFC3339), Brief: "冒险等阶达到三十级可参与本次挑战。", Updated: now(), Sequence: 2}
	storageExec(t, f.a.db, "INSERT INTO docs(id,game,hash,body,state) VALUES(?,?,'h','{}','ai')", ev.Doc, game)
	storageExec(t, f.a.db, "INSERT INTO events VALUES(?,?,?,?,?)", id, ev.Doc, pack(ev), ev.Sequence, ev.Updated)
	return ev
}
func TestAssistantScheduleGroupingAndScopedCompletion(t *testing.T) {
	f := newAssistantFixture(t, false, eventScope)
	end := time.Now().UTC().Add(3 * time.Hour)
	a := addBriefEvent(t, f, "ys-a", "ys", "风之旅活动开启", end)
	addBriefEvent(t, f, "ys-b", "ys", "海岛探险", end)
	addBriefEvent(t, f, "ak-c", "ak", "不可见日程", end)
	day := end.Format(time.DateOnly)
	r := f.tool("get_briefing", toolResult{"date": day, "timezone": "UTC"}, false)
	if strings.Contains(pack(r), "不可见") || len(r["focus"].([]any)) != 1 || len(r["focus"].([]any)[0].(toolResult)["ids"].([]any)) != 2 || !strings.Contains(pack(r["briefs"]), "参与条件") || strings.Contains(pack(r["focus"]), "开启") {
		t.Fatal(r)
	}
	f.tool("get_briefing", toolResult{"timezone": "../bad"}, true)
	f.tool("list_schedule", toolResult{"timezone": "Local"}, true)
	input := toolResult{"id": "ak-c", "done": true, "revision": 0, "sequence": 2}
	f.tool("set_event_completion", input, true)
	input["id"] = a.ID
	input["sequence"] = 1
	f.tool("set_event_completion", input, true)
	input["sequence"] = 2
	for range 2 {
		if got := f.tool("set_event_completion", input, false); got["revision"] != float64(1) {
			t.Fatal(got)
		}
	}
	input["done"] = false
	f.tool("set_event_completion", input, true)
	list := f.tool("list_schedule", toolResult{"from": day, "timezone": "UTC", "ending": true}, false)
	if !strings.Contains(pack(list), `"done":true`) || len(list["schedule"].([]any)) != 2 || list["timezone"] != "UTC" {
		t.Fatal(list)
	}
	input["revision"] = 1
	f.tool("set_event_completion", input, false)
	if p, _, _ := accountPrefs(f.a.db, "alice"); p.completed(a) {
		t.Fatal(p)
	}
	if _, rev, _ := accountPrefs(f.a.db, "bob"); rev != 0 {
		t.Fatal("wrote other account")
	}
	f.tool("set_changes_seen", toolResult{"ids": []int{1}}, true)
	f.tool("set_completion", toolResult{"instance": "x", "version": 0, "done": true}, true)
}

func TestAssistantScopedReceiptsAndRevocation(t *testing.T) {
	f := newAssistantFixture(t, false, changeScope, codeScope)
	a := addBriefEvent(t, f, "ys-a", "ys", "风之旅", time.Now().Add(time.Hour))
	b := addBriefEvent(t, f, "ak-b", "ak", "另一个游戏", time.Now().Add(time.Hour))
	for i, ev := range []Event{a, b, a} {
		uid := "alice"
		if i == 2 {
			uid = "bob"
		}
		storageExec(t, f.a.db, "INSERT INTO subscription_changes(id,uid,event,at,previous,current) VALUES(?,?,?,?,?,?)", i+1, uid, ev.ID, now(), pack(stamp(Event{})), pack(stamp(ev)))
	}
	b1 := f.tool("get_briefing", struct{}{}, false)
	if len(b1["changes"].([]any)) != 0 {
		t.Fatal("wrong game for previous stub")
	}
	storageExec(t, f.a.db, "UPDATE subscription_changes SET previous=current")
	if r := f.tool("get_briefing", struct{}{}, false); len(r["changes"].([]any)) != 1 {
		t.Fatal(r)
	}
	for _, id := range []int{2, 3, 4, 1} {
		f.tool("set_changes_seen", toolResult{"ids": []int{1, id}}, true)
	}
	if sqlCount(t, f.a, "subscription_changes WHERE seen=1") != 0 {
		t.Fatal("partial receipt transaction")
	}
	f.tool("set_changes_seen", toolResult{"ids": []int{1}}, false)
	if sqlCount(t, f.a, "subscription_changes WHERE seen=1") != 1 {
		t.Fatal("wrong read count")
	}
	var id string
	if err := f.a.db.QueryRow("SELECT id FROM assistant_grants").Scan(&id); err != nil {
		t.Fatal(err)
	}
	path := "me/assistants/" + id + "/scopes/" + changeScope
	if call(f.a, "DELETE", path, "", "", f.other).Code != 404 || call(f.a, "DELETE", path, "", "", f.owner).Code != 200 {
		t.Fatal("wrong owner")
	}
	f.tool("set_changes_seen", toolResult{"ids": []int{1}}, true)
	info := f.tool("list_subscriptions", struct{}{}, false)
	if pack(info["scopes"]) != pack([]string{readScope, codeScope}) {
		t.Fatal(info["scopes"])
	}
	req := url.Values{"grant_type": {"refresh_token"}, "client_id": {f.client}, "refresh_token": {f.refresh}}
	renewed := f.remote("/oauth/token", req.Encode(), "", 200)
	if renewed["scope"] != scopeString(false, codeScope) {
		t.Fatal("revoked scope restored")
	}
}

func addBriefDrop(t *testing.T, f *assistantFixture) codeDrop {
	d := codeDrop{ID: "codes-ys-0123456789abcdef", Game: "ys", Version: "6.1", Revision: 2, Anchor: now(), End: time.Now().Add(3 * time.Hour).Format(time.RFC3339), Sources: []codeSource{{Label: "公告", URL: "https://example.com/notice"}}, Codes: []giftCode{{ID: "gift-1", Value: "TESTONE", Reward: "原石 × 100"}, {ID: "gift-2", Value: "TESTTWO"}, {ID: "gift-3", Value: "TESTTHREE"}, {ID: "gone", Value: "REVOKED", Revoked: true}, {ID: "future", Value: "UNPUBLISHED", Released: now() + 300}}}
	storageExec(t, f.a.db, "INSERT INTO code_drops VALUES(?,?,?,?)", d.ID, d.Game, d.Anchor, pack(d))
	return d
}
func TestAssistantCodesAndAtomicMarks(t *testing.T) {
	f := newAssistantFixture(t, false, codeScope)
	d := addBriefDrop(t, f)
	for _, path := range []string{"code-drops", "code-drops/" + d.ID, "events/" + d.ID} {
		if w := call(f.a, "GET", path, "", ""); w.Code != 200 || strings.Contains(w.Body.String(), "UNPUBLISHED") {
			t.Fatal("future code visible", path)
		}
	}
	if w := call(f.a, "PUT", "me/code-marks/future", pack(toolResult{"done": true}), "", f.owner); w.Code != 404 {
		t.Fatal("future code marked")
	}
	r := f.tool("list_codes", toolResult{"game": "ys", "timezone": "America/New_York"}, false)
	if len(r["drops"].([]any)) != 1 || !strings.Contains(pack(r), "原石") || !strings.Contains(pack(r), "remainingSeconds") || !strings.Contains(pack(r), "example.com/notice") || strings.Contains(pack(r), "REVOKED") || strings.Contains(pack(r), "UNPUBLISHED") {
		t.Fatal(r)
	}
	f.tool("list_codes", toolResult{"game": "zzz"}, true)
	in := toolResult{"drop": d.ID, "revision": d.Revision, "ids": []string{"gift-1", "gone"}, "done": true}
	f.tool("set_code_marks", in, true)
	if sqlCount(t, f.a, "code_marks") != 0 {
		t.Fatal("partial mark")
	}
	in["ids"] = []string{"gift-1", "gift-2", "gift-3"}
	in["revision"] = 1
	f.tool("set_code_marks", in, true)
	in["revision"] = 2
	for range 2 {
		f.tool("set_code_marks", in, false)
	}
	if sqlCount(t, f.a, "code_marks WHERE uid='alice'") != 3 || len(f.tool("get_briefing", struct{}{}, false)["codes"].([]any)) != 0 {
		t.Fatal("pending codes not filtered")
	}
	in["done"] = false
	f.tool("set_code_marks", in, false)
	if len(f.tool("get_briefing", struct{}{}, false)["codes"].([]any)) != 3 {
		t.Fatal("undo failed")
	}
	for _, end := range []string{"", time.Now().In(cn).AddDate(0, 0, 1).Format(time.DateOnly), d.End} {
		d.Conflict = len(end) > 10
		d.End = end
		storageExec(t, f.a.db, "UPDATE code_drops SET body=?", pack(d))
		if r = f.tool("list_codes", struct{}{}, false); strings.Contains(pack(r), "remainingSeconds") {
			t.Fatal("invented deadline", r)
		}
	}
	f.tool("set_code_marks", in, true)
}

func assistantDraftPath(result toolResult) string {
	u, _ := url.Parse(result["url"].(string))
	return "drafts/" + u.Query().Get("id")
}
func TestAssistantDropDraftSeparateFromGame(t *testing.T) {
	f := newAssistantFixture(t, false)
	d := addBriefDrop(t, f)
	edit := toolResult{"game": "ys", "kind": "code", "enable": true, "mode": "each", "deadline": true}
	ok := toolResult{"approve": true}
	f.site(assistantDraftPath(f.tool("preview_subscription", edit, false)), ok, 200)
	edit["drop"] = d.ID
	edit["mode"] = "first"
	edit["deadline"] = false
	stale := assistantDraftPath(f.tool("preview_subscription", edit, false))
	d.Revision++
	storageExec(t, f.a.db, "UPDATE code_drops SET body=?", pack(d))
	f.site(stale, ok, 409)
	path := assistantDraftPath(f.tool("preview_subscription", edit, false))
	w := call(f.a, "GET", "me/"+path, "", "", f.owner)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "6.1") {
		t.Fatal(w.Body.String())
	}
	f.site(path, toolResult{"approve": true, "codes": codeRule{Mode: "first", Calendar: true}}, 200)
	p, _, _ := accountPrefs(f.a.db, "alice")
	if got := p.codePrefs("ys", d.ID); got.Mode != "first" || !got.Calendar || got.Deadline || p.Games["ys"].Codes.Mode != "each" || !p.Games["ys"].Codes.Deadline {
		t.Fatal(p)
	}
	f.site(assistantDraftPath(f.tool("preview_subscription", toolResult{"game": "ys", "kind": "code", "drop": d.ID, "enable": false}, false)), ok, 200)
	p, _, _ = accountPrefs(f.a.db, "alice")
	if p.codePrefs("ys", d.ID).any() || !p.codePrefs("ys", "").any() {
		t.Fatal("single programme changed global setting")
	}
	edit["game"] = "zzz"
	f.tool("preview_subscription", edit, true)
}

func TestAssistantBriefingPreferencesAndDelivery(t *testing.T) {
	f := newAssistantFixture(t, false)
	d := addBriefDrop(t, f)
	p := toolResult{"timezone": "America/Los_Angeles", "time": "19:30", "range": "week", "sections": []string{"codes", "changes"}, "dedupe": true, "skipEmpty": true}
	path := assistantDraftPath(f.tool("preview_briefing", p, false))
	if sqlCount(t, f.a, "assistant_briefings") != 0 {
		t.Fatal("preview wrote preferences")
	}
	if w := call(f.a, "GET", "me/"+path, "", "", f.owner); w.Code != 200 || !strings.Contains(w.Body.String(), "briefing") {
		t.Fatal(w.Body.String())
	}
	f.site(path, toolResult{"approve": true}, 200)
	f.site(path, toolResult{"approve": true}, 404)
	var profile briefingProfile
	if w := call(f.a, "GET", "me/briefing", "", "", f.owner); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &profile) != nil || profile.Revision != 1 || profile.Settings.Time != "19:30" {
		t.Fatal(w.Body.String())
	}
	f.tool("preview_briefing", toolResult{"sections": []string{"email"}}, true)
	f.tool("preview_briefing", toolResult{"time": "25:00"}, true)
	if call(f.a, "PUT", "me/briefing", pack(briefingProfile{0, profile.Settings}), "", f.owner).Code != 409 {
		t.Fatal("lost update")
	}
	req := toolResult{"scheduled": true}
	if w := call(f.a, "POST", "me/briefing/preview", pack(toolResult{"settings": profile.Settings}), "", f.owner); w.Code != 200 || sqlCount(t, f.a, "assistant_snapshots") != 0 {
		t.Fatal("preview", w.Code, w.Body.String())
	}
	first := f.tool("get_briefing", req, false)
	if len(first["codes"].([]any)) != 3 || first["silent"] != false || len(first["tasks"].([]any)) != 0 || first["timezone"] != "America/Los_Angeles" {
		t.Fatal(first)
	}
	f.tool("get_briefing", struct{}{}, false)
	next := f.tool("get_briefing", req, false)
	if next["silent"] != true || !next["empty"].(bool) {
		t.Fatal(next)
	}
	before := f.tool("get_briefing", toolResult{"incremental": true}, false)
	cursor := before["nextCursor"]
	d.Codes = append(d.Codes, giftCode{ID: "gift-4", Value: "NEWGIFT"})
	d.Revision++
	storageExec(t, f.a.db, "UPDATE code_drops SET body=?", pack(d))
	for _, in := range []toolResult{{"cursor": cursor}, req} {
		after := f.tool("get_briefing", in, false)
		if len(after["codes"].([]any)) != 1 || !strings.Contains(pack(after["codes"]), "NEWGIFT") {
			t.Fatal("bad delta", after)
		}
	}
	f.tool("get_briefing", toolResult{"cursor": cursor, "game": "ys"}, true)
	storageExec(t, f.a.db, "UPDATE assistant_snapshots SET expires=1")
	f.tool("get_briefing", toolResult{"cursor": cursor}, true)
	if sqlCount(t, f.a, "assistant_snapshots WHERE items LIKE '%GIFT%'") != 0 {
		t.Fatal("stored raw codes")
	}
	f.a.pruneAssistants()
	if sqlCount(t, f.a, "assistant_snapshots") != 0 {
		t.Fatal("expired snapshots retained")
	}
}

func TestAssistantTimezoneAndFocusPrecision(t *testing.T) {
	at, _ := time.Parse(time.RFC3339, "2026-11-01T07:00:00Z")
	s := assistantSession{at: at}
	loc := s.zone("America/Los_Angeles")
	start, end, err := s.window("2026-11-01", "2026-12-02", 0, loc)
	if err != nil || end.Sub(start) != 31*24*time.Hour+time.Hour {
		t.Fatal("31 local days across DST", start, end, err)
	}
	if _, _, err = s.window("2026-11-01", "2026-12-03", 0, loc); err == nil {
		t.Fatal("accepted 32 days")
	}
	day := "2026-11-01"
	if localStamp("2026-11-02T05:00:00+08:00", loc) != "2026-11-01T13:00:00-08:00" || localStamp(day, loc) != day {
		t.Fatal("incorrect conversion")
	}
	var entries []scheduleEntry
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		ev := changeStamp{ID: id, Game: "ys", Title: id, Start: day + "T09:00:00-08:00", End: day + "T12:00:00-08:00"}
		if id == "c" {
			ev.Game = "zzz"
		}
		if id == "d" || id == "e" {
			ev.End = day
		}
		if id == "f" {
			ev.Tentative = true
		}
		entries = append(entries, scheduleEntry{Event: ev})
	}
	groups := groupFocus(entries, day, at, nil)
	if len(groups) != 4 {
		t.Fatal(groups)
	}
	entries[0].Edge = "start"
	if g := groupFocus(entries[:1], day, at, []string{"starts"}); len(g) != 1 || g[0].Edge != "start" {
		t.Fatal(g)
	}
}

func TestAssistantBriefingWebRevisionAndGrantBoundary(t *testing.T) {
	f := newAssistantFixture(t, false)
	if w := call(f.a, "GET", "me/briefing", "", ""); w.Code != 401 {
		t.Fatal("unauthenticated preview")
	}
	settings := briefingOptions{Timezone: "UTC", Time: "20:00", Range: "7d", Sections: []string{"weekly"}}
	if w := call(f.a, "POST", "me/briefing/preview", pack(toolResult{"settings": settings}), "", f.owner); w.Code != 200 || !strings.Contains(w.Body.String(), "ak") {
		t.Fatal(w.Body.String())
	}
	var grant string
	if err := f.a.db.QueryRow("SELECT id FROM assistant_grants").Scan(&grant); err != nil {
		t.Fatal(err)
	}
	payload := pack(toolResult{"settings": settings, "grant": grant})
	if w := call(f.a, "POST", "me/briefing/preview", payload, "", f.owner); w.Code != 200 || strings.Contains(w.Body.String(), "ak") {
		t.Fatal(w.Body.String())
	}
	if w := call(f.a, "POST", "me/briefing/preview", payload, "", f.other); w.Code != 409 {
		t.Fatal("foreign grant")
	}
	draft := assistantDraftPath(f.tool("preview_briefing", toolResult{"time": "18:00"}, false))
	if w := call(f.a, "PUT", "me/briefing", pack(briefingProfile{0, settings}), "", f.owner); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	f.site(draft, toolResult{"approve": true}, 409)
	if r := f.tool("get_briefing", toolResult{"scheduled": true}, false); r["empty"] != true || r["silent"] != false || r["incremental"] != false {
		t.Fatal(r)
	}
}
