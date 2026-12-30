package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestActivityUpgrade(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	storageExec(t, db, "PRAGMA foreign_keys=ON")
	for _, step := range migrations[:8] {
		storageExec(t, db, step)
	}
	storageExec(t, db, `PRAGMA user_version=8;
		INSERT INTO accounts(id,created,rev) VALUES('legacy',1,35);
		INSERT INTO paused_notifications VALUES('legacy')`)
	started := now()
	upgrade := func() {
		t.Helper()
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
	}
	upgrade()
	a := &App{db: db}
	if sqlCount(t, a, `account_activity WHERE uid='legacy' AND observed_since>=?
		AND idle_since=observed_since AND last_login=0 AND last_active=0 AND last_calendar=0 AND last_assistant=0`, started) != 1 {
		t.Fatal("legacy account must start with an empty observation window")
	}
	storageExec(t, db, "UPDATE account_activity SET observed_since=100,last_calendar=250")
	upgrade()
	if sqlCount(t, a, `account_activity t JOIN accounts a ON a.id=t.uid JOIN paused_notifications p ON p.uid=a.id
		WHERE t.observed_since=100 AND t.idle_since=250 AND a.rev=35`) != 1 {
		t.Fatal("reopening changed monitoring, subscription revision or manual pause")
	}
	storageExec(t, db, "DELETE FROM accounts WHERE id='legacy'")
	if sqlCount(t, a, "account_activity") != 0 {
		t.Fatal("orphaned monitoring data")
	}
}

func TestActivityBrowser(t *testing.T) {
	a := testApp(t)
	c := testPlayer(t, a, "player", Prefs{})
	var login int64
	if err := a.db.QueryRow("SELECT last_login FROM account_activity WHERE uid='player' AND last_login=last_active").Scan(&login); err != nil || login == 0 {
		t.Fatal("session creation not recorded", err)
	}
	// Simulate a user returning with an older, still valid session.
	old := now() - 86400
	storageExec(t, a.db, "UPDATE account_activity SET last_login=?,last_active=?", old, old)
	for _, path := range []string{"me", "me/tasks", "me/changes", "me/assistants"} {
		w := call(a, "GET", path, "", "", c)
		if w.Code != 200 || strings.Contains(w.Body.String(), "lastActive") {
			t.Fatal("polling response", path, w.Code)
		}
	}
	if call(a, "POST", "me/activity", "{}", "").Code != 401 ||
		call(a, "POST", "me/activity", `{"at":9999999999}`, "", c).Code != 400 ||
		call(a, "PUT", "me/subscriptions", `{"revision":9,"prefs":{}}`, "", c).Code != 409 {
		t.Fatal("invalid activity or stale update accepted")
	}
	req := httptest.NewRequest("POST", "/api/v1/me/activity", strings.NewReader("{}"))
	req.Header.Set("X-Gentian", "1")
	req.Header.Set("X-Gentian-Account", "other")
	req.Header.Set("Origin", a.origin)
	req.AddCookie(c)
	out := httptest.NewRecorder()
	a.handler().ServeHTTP(out, req)
	if out.Code != 409 || sqlCount(t, a, "account_activity WHERE last_active=?", old) != 1 {
		t.Fatal("polling, failed request or stale tab counted as a visit")
	}
	visit := func() int { return call(a, "POST", "me/activity", "{}", "", c).Code }
	if visit() != 200 || sqlCount(t, a, "account_activity WHERE last_active>? AND last_login=?", old, old) != 1 {
		t.Fatal("visit must update activity without refreshing login")
	}
	recent := now() - 30
	storageExec(t, a.db, "UPDATE account_activity SET last_active=?", recent)
	if visit() != 200 || sqlCount(t, a, "account_activity WHERE last_active=?", recent) != 1 {
		t.Fatal("visits not throttled")
	}
	storageExec(t, a.db, "UPDATE account_activity SET last_active=?", old)
	if call(a, "PUT", "me/subscriptions", `{"revision":0,"prefs":{}}`, "", c).Code != 200 ||
		call(a, "POST", "auth/logout", "{}", "", c).Code != 200 || visit() != 401 ||
		sqlCount(t, a, "account_activity WHERE last_active>? AND last_login=?", old, old) != 1 ||
		sqlCount(t, a, "accounts WHERE rev=1") != 1 {
		t.Fatal("committed change or login lost on logout, or monitoring changed revision")
	}
}

func TestActivityChannels(t *testing.T) {
	f := newAssistantFixture(t, false)
	a := f.a
	feed := a.newCalendar()
	address, err := a.calendarAddress(feed)
	if err != nil {
		t.Fatal(err)
	}
	storageExec(t, a.db, "UPDATE accounts SET calendar=? WHERE id='alice'", feed)
	storageExec(t, a.db, "UPDATE account_activity SET last_login=1,last_active=2")
	f.tool("get_briefing", toolResult{"timezone": "../bad"}, true)
	request := func(method, tag string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, address, nil)
		r.Header.Set("If-None-Match", tag)
		a.handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(method, w.Code, want)
		}
		return w.Header().Get("ETag")
	}
	request("HEAD", "", 200)
	if sqlCount(t, a, "account_activity WHERE last_calendar=0 AND last_assistant=0") != 2 {
		t.Fatal("HEAD or failed tool counted as access")
	}
	tag := request("GET", "", 200)
	if sqlCount(t, a, "account_activity WHERE uid='alice' AND last_calendar>0") != 1 {
		t.Fatal("calendar use not recorded")
	}
	storageExec(t, a.db, "UPDATE account_activity SET last_calendar=0")
	request("GET", tag, 304)
	f.tool("list_subscriptions", struct{}{}, false)
	storageExec(t, a.db, "DELETE FROM assistant_grants")
	if sqlCount(t, a, "account_activity WHERE uid='alice' AND last_calendar>0 AND last_assistant>0 AND last_active=2 AND last_login=1") != 1 ||
		sqlCount(t, a, "account_activity WHERE uid='bob' AND last_calendar=0 AND last_assistant=0") != 1 {
		t.Fatal("passive signals were lost, marked as interactive or assigned to another account")
	}
	storageExec(t, a.db, "UPDATE accounts SET calendar=NULL; UPDATE account_activity SET last_calendar=0")
	request("GET", "", 404)
	if sqlCount(t, a, "account_activity WHERE last_calendar>0") != 0 {
		t.Fatal("revoked calendar access recorded")
	}
}

func TestActivityGroups(t *testing.T) {
	a := testApp(t)
	at := now()
	week, month, quarter := at-7*86400, at-30*86400, at-90*86400
	// Check exact cutoffs using the same fixed timestamp for every query.
	for i, tc := range []struct {
		start, active, calendar, assistant int64
		want                               string
	}{
		{1, week + 1, 0, 0, "week"},
		{1, week, at, 0, "month"},
		{1, month + 1, 0, 0, "month"},
		{1, month, at, 0, "service"},
		{1, 0, 0, month + 1, "service"},
		{1, month, 0, 0, "quiet"},
		{1, 0, month, 0, "quiet"},
		{1, 0, 0, quarter + 1, "quiet"},
		{1, quarter, 0, 0, "inactive"},
		{month + 1, 0, 0, 0, "observing"},
		{month, 0, 0, 0, "quiet"},
		{quarter, 0, 0, 0, "inactive"},
	} {
		id := fmt.Sprint(i)
		storageExec(t, a.db, "INSERT INTO accounts(id,created) VALUES(?,1)", id)
		storageExec(t, a.db, "UPDATE account_activity SET observed_since=?,last_active=?,last_calendar=?,last_assistant=? WHERE uid=?", tc.start, tc.active, tc.calendar, tc.assistant, id)
		var band string
		if err := a.db.QueryRow(activityGroups+"SELECT band FROM activity WHERE uid=?", append(activityCutoffs(at), id)...).Scan(&band); err != nil || band != tc.want {
			t.Errorf("case %d: got %s, want %s (%v)", i, band, tc.want, err)
		}
	}
}

func TestAdminActivityFilters(t *testing.T) {
	a := testApp(t)
	for i := range 18 {
		id := fmt.Sprintf("sample-%02d", i)
		storageExec(t, a.db, "INSERT INTO accounts(id,email,created) VALUES(?,?,?)", id, id+"@example.org", 100-i)
	}
	storageExec(t, a.db, `UPDATE account_activity SET observed_since=1 WHERE uid<>'sample-17';
		UPDATE account_activity SET last_calendar=unixepoch()-200*86400 WHERE uid='sample-14';
		UPDATE account_activity SET last_active=unixepoch()-100*86400 WHERE uid='sample-15';
		UPDATE account_activity SET last_assistant=unixepoch() WHERE uid='sample-16';
		INSERT INTO paused_notifications VALUES('sample-15'),('sample-16'),('sample-17')`)
	type results struct {
		Total          int
		ActivityCounts map[string]int
		Items          []userRow
	}
	list := func(filter string) results {
		t.Helper()
		w := call(a, "GET", "admin/users?"+filter, "", a.admin)
		var page results
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || strings.Contains(w.Body.String(), "sample-15@") {
			t.Fatal("invalid admin response", w.Body.String())
		}
		return page
	}
	all := list("")
	if all.Total != 18 || len(all.Items) != 15 || !maps.Equal(all.ActivityCounts, map[string]int{"week": 0, "month": 0, "service": 1, "quiet": 0, "inactive": 16, "observing": 1}) {
		t.Fatal("distribution must cover all pages", all.ActivityCounts)
	}
	second := list("activity=inactive&page=2")
	if second.Total != 16 || len(second.Items) != 1 || second.Items[0].ID != "sample-15" || second.Items[0].IdleDays < 90 || !maps.Equal(second.ActivityCounts, all.ActivityCounts) {
		t.Fatal("filtered pagination", second)
	}
	combo := list("activity=service&channel=paused&q=SAMPLE-1")
	if combo.Total != 1 || combo.ActivityCounts["inactive"] != 1 || combo.ActivityCounts["observing"] != 1 || len(combo.Items) != 1 || combo.Items[0].ID != "sample-16" || combo.Items[0].LastAssistant == 0 || !combo.Items[0].Paused {
		t.Fatal("combined filters", combo)
	}
	if p := list("activity=inactive&q=sample-17%40example.org"); p.Total != 0 || len(p.Items) != 0 || p.ActivityCounts["observing"] != 1 {
		t.Fatal("empty activity filter", p)
	}
	for query, want := range map[string]int{
		"minIdleDays=180":                               15,
		"minIdleDays=365":                               14,
		"minIdleDays=120&channel=paused":                0,
		"minIdleDays=150&activity=inactive&q=sample-14": 1,
	} {
		if p := list(query); p.Total != want || len(p.Items) != want {
			t.Errorf("%s: got %d, want %d", query, p.Total, want)
		}
	}
	for _, bad := range []string{"activity=invalid", "minIdleDays=-1", "minIdleDays=0", "minIdleDays=9223372036854775807"} {
		if call(a, "GET", "admin/users?"+bad, "", a.admin).Code != 400 {
			t.Error("invalid activity filter accepted", bad)
		}
	}
	if sqlCount(t, a, "accounts") != 18 || sqlCount(t, a, "paused_notifications") != 3 {
		t.Fatal("monitoring changed accounts or manual pauses")
	}
}
