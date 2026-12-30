package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMuteKeepsCalendarsAndPersonalChanges(t *testing.T) {
	ev := Event{ID: "new", Aliases: []string{"old"}, Game: "ys", Kind: "event", Title: "活动", Start: "2027-01-01T10:00:00Z", End: "2027-01-05T10:00:00Z"}
	clock, _ := time.Parse(time.RFC3339, ev.Start)
	for _, p := range []Prefs{
		{Games: map[string]Rule{"ys": {Types: []string{"event"}, Before: 60, Last: 1440}}},
		{Overrides: map[string]bool{"old": true}},
	} {
		p.CalendarAlarms = true
		p.Muted = map[string]bool{"old": true}
		rule, ok := p.match(ev)
		if !ok || p.completed(ev) || len(reminders(ev, rule, clock.Add(-time.Hour))) != 0 || p.wantsChange(ev) || !followsChange(p, ev) {
			t.Fatalf("muted event must stay visible without notifications: %+v", rule)
		}
		for _, mode := range []string{"full", "both", "start", "end"} {
			p.CalendarMode = mode
			body := calendarBody([]Event{ev}, p, "https://example.org")
			if !strings.Contains(body, "BEGIN:VEVENT") || strings.Contains(body, "BEGIN:VALARM") {
				t.Fatal(body)
			}
		}
		delete(p.Muted, "old")
		rule, ok = p.match(ev)
		if !ok || len(reminders(ev, rule, clock.Add(-time.Hour))) != 1 || !p.wantsChange(ev) || !strings.Contains(calendarBody([]Event{ev}, p, "https://example.org"), "BEGIN:VALARM") {
			t.Fatal("unmute should restore original rule")
		}
	}
}

func TestSubscriptionAccountGuardAndOtherDevices(t *testing.T) {
	a := testApp(t)
	c := testPlayer(t, a, "player", Prefs{})
	storageExec(t, a.db, "INSERT INTO devices VALUES(?,?,?,?,?)", "other", "player", "body", "different-session", now())
	body := `{"revision":0,"prefs":{"muted":{"event":true}}}`
	for _, uid := range []string{"stale", "player"} {
		r := httptest.NewRequest("PUT", "/api/v1/me/subscriptions", strings.NewReader(body))
		r.Header.Set("Origin", a.origin)
		r.Header.Set("X-Gentian", "1")
		r.Header.Set("X-Gentian-Account", uid)
		r.AddCookie(c)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if uid == "stale" && w.Code != 409 || uid == "player" && w.Code != 200 {
			t.Fatal(uid, w.Code, w.Body.String())
		}
	}
	var u struct {
		OtherPush, Push bool
		Prefs           Prefs
		Revision        int
	}
	w := call(a, "GET", "me", "", "", c)
	if json.Unmarshal(w.Body.Bytes(), &u) != nil || !u.OtherPush || u.Push || !u.Prefs.Muted["event"] || u.Revision != 1 {
		t.Fatal(w.Body.String())
	}
}

func TestFirstAssistantTaskOrCodeKeepsEventLeadTimes(t *testing.T) {
	enabled := true
	for _, edit := range []subscriptionEdit{{Game: "ys", Task: "daily", Enable: &enabled}, {Game: "ys", Kind: "code", Enable: &enabled}} {
		d := draftBody{Edit: edit, Cycle: &cycleSpec{Game: "ys", ID: "daily", Days: 1}}
		p := Prefs{Games: map[string]Rule{}, Overrides: map[string]bool{"event": true}}
		r, err := d.apply(p, nil)
		if err != nil || r.Before != 60 || r.Last != 1440 || len(r.Types) != 0 {
			t.Fatal(r, err)
		}
		r.Before, r.Last = 0, 0
		p.Games["ys"] = r
		r, err = d.apply(p, nil)
		if err != nil || r.Before != 0 || r.Last != 0 {
			t.Fatal("explicitly disabled reminders must remain off", r, err)
		}
	}
}
