package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSaveAndConnectCalendar(t *testing.T) {
	a := testApp(t)
	raw := token()
	storageExec(t, a.db, "INSERT INTO accounts(id,created) VALUES('player',?)", now())
	storageExec(t, a.db, "INSERT INTO sessions VALUES(?,'player',?,?)", digest(raw), now()+60, now())
	c := &http.Cookie{Name: "gt_session", Value: raw}
	type state struct {
		Revision int
		Calendar string
	}
	request := func(method, path string, data any, want int) state {
		t.Helper()
		w := call(a, method, path, pack(data), "", c)
		if w.Code != want {
			t.Fatalf("%s %s got %d, want %d", method, path, w.Code, want)
		}
		var s state
		if w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &s) != nil {
			t.Fatal("missing subscription state")
		}
		return s
	}
	save := func(revision int, ensure bool, want int) state {
		t.Helper()
		p := Prefs{Games: map[string]Rule{"ys": {Types: []string{"event"}}}}
		return request("PUT", "me/subscriptions", map[string]any{"revision": revision, "prefs": p, "ensureCalendar": ensure}, want)
	}
	readFeed := func(address string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", address, nil))
		if w.Code != want || want == 200 && !strings.Contains(w.Body.String(), "BEGIN:VCALENDAR") {
			t.Fatal("unexpected calendar availability")
		}
	}
	if call(a, "PUT", "me/calendars", "{}", "").Code != 401 {
		t.Fatal("anonymous calendar creation")
	}
	save(12, true, 409)
	if s := request("GET", "me", nil, 200); s.Calendar != "" || s.Revision != 0 {
		t.Fatal("stale request created a feed")
	}
	s := save(0, true, 200)
	if s.Revision != 1 || !strings.HasPrefix(s.Calendar, a.origin+"/cal/") || request("GET", "me", nil, 200) != s {
		t.Fatal("save did not return current revision and feed")
	}
	readFeed(s.Calendar, 200)
	if save(1, true, 200).Calendar != s.Calendar || save(2, false, 200).Calendar != s.Calendar || request("PUT", "me/calendars", nil, 200).Calendar != s.Calendar {
		t.Fatal("existing feed was rotated")
	}
	next := request("POST", "me/calendars", nil, 200).Calendar
	if next == s.Calendar {
		t.Fatal("explicit reset failed")
	}
	readFeed(s.Calendar, 404)
	readFeed(next, 200)
	if request("DELETE", "me/calendars", nil, 200).Calendar != "" || save(3, false, 200).Calendar != "" {
		t.Fatal("revoked feed recreated")
	}
	readFeed(next, 404)
	created := request("PUT", "me/calendars", nil, 200).Calendar
	readFeed(created, 200)
	if save(4, true, 200).Calendar != created {
		t.Fatal("save invalidated the other tab's link")
	}
}
