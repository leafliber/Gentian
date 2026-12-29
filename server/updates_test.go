package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPersonalChangesSurviveDeliveryAndRace(t *testing.T) {
	a := testApp(t)
	d := notice()
	first := runNotice(t, a, d)
	mailingList(t, a, first.ID)
	session := func(uid string) *http.Cookie {
		raw := token()
		storageExec(t, a.db, "INSERT INTO sessions VALUES(?,?,?,?)", digest(raw), uid, now()+90, now())
		return &http.Cookie{Name: "gt_session", Value: raw}
	}
	user, other := session("no-channel"), session("other")
	get := func(c *http.Cookie) []subscriptionChange {
		w := call(a, "GET", "me/changes", "", "", c)
		var list []subscriptionChange
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
			t.Fatalf("read %d %s", w.Code, w.Body)
		}
		return list
	}
	mark := func(c *http.Cookie, id int64, seen bool) {
		w := call(a, "PUT", "me/changes", pack(map[string]any{"ids": []int64{id}, "seen": seen}), "", c)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if call(a, "GET", "me/changes", "", "").Code != 401 {
		t.Fatal("anonymous history access")
	}
	change := func(day string) { d.Text = strings.Replace(notice().Text, "04/10", "04/"+day, 1); runNotice(t, a, d) }
	change("11")
	if len(get(other)) != 0 || len(get(user)) != 1 || len(get(session("completed"))) != 0 || len(get(session("override"))) != 1 {
		t.Fatal("incorrect audience")
	}
	old := get(user)[0]
	mark(other, old.ID, true)
	if len(get(user)) != 1 {
		t.Fatal("cross-account ack")
	}
	change("13")
	mark(user, old.ID, true)
	current := get(user)
	if len(current) != 1 || current[0].Previous.End != first.End || !strings.Contains(current[0].Current.End, "04-13") {
		t.Fatal(current)
	}
	mark(user, current[0].ID, true)
	if len(get(user)) != 0 {
		t.Fatal("read changes remain")
	}
	mark(user, current[0].ID, false)
	if len(get(user)) != 1 {
		t.Fatal("undo read failed")
	}
	change("10")
	if len(get(user)) != 0 {
		t.Fatal("original date restored")
	}
	change("12")
	mark(user, get(user)[0].ID, true)
	change("15")
	if !strings.Contains(get(user)[0].Previous.End, "04-12") {
		t.Fatal("read baseline lost")
	}
}
func TestBriefRequiresBodyEvidence(t *testing.T) {
	d := notice()
	s := suggestion{Title: "春日活动", Kind: "event", Evidence: d.Text, Start: "2091/04/01 10:00", Brief: "完成三个挑战即可获得名片"}
	ev, why := checkSuggestion(d, s, false)
	if why != "" || ev.Brief != "" {
		t.Fatal(ev, why)
	}
	d.Text += "。" + s.Brief
	ev, why = checkSuggestion(d, s, false)
	if why != "" || ev.Brief != s.Brief {
		t.Fatal(ev, why)
	}
}

func TestPublicChangeFeedAndVersionProjection(t *testing.T) {
	d := notice()
	d.Title = "「春日」3.4版本更新说明"
	v := Event{ID: "v", Doc: d.ID, Kind: "version", Game: d.Game, Title: "版本维护", Start: "2091-04-10T09:00:00+08:00", Method: "ai", Tentative: true}
	a := reviewFixture(t, []Document{d}, []Event{v})
	fresh := func() []subscriptionChange {
		w := call(a, "GET", "changes", "", "")
		var list []subscriptionChange
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || strings.Contains(w.Body.String(), "uid") {
			t.Fatal(w.Code, w.Body)
		}
		return list
	}
	if len(fresh()) != 0 {
		t.Fatal("unexpected initial change")
	}
	c, err := a.config()
	if err != nil {
		t.Fatal(err)
	}
	docs, err := a.bulletins(d.Game)
	if err != nil {
		t.Fatal(err)
	}
	task := reviewTask{ev: v, src: docs[v.Doc], key: "first"}
	checked := review{Check: Check{Doc: v.Doc, Method: "复核"}}
	if err = a.saveReview(c, task, checked, docs); err != nil {
		t.Fatal(err)
	}
	if l := fresh(); len(l) != 1 || l[0].Reason != "时间已确认" || !l[0].Previous.Tentative || l[0].Current.Tentative {
		t.Fatal(l)
	}
	mailingList(t, a, v.ID)
	if err = a.saveReview(c, task, checked, docs); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = a.db.QueryRow("SELECT count(*) FROM subscription_changes").Scan(&count); err != nil || count != 0 {
		t.Fatal("new user saw historical confirmation", err, count)
	}
	w := call(a, "GET", "events", "", "")
	var events []Event
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &events) != nil || len(events) != 1 || events[0].SourceTitle != d.Title || events[0].Title != v.Title {
		t.Fatal(w.Code, w.Body)
	}
	storageExec(t, a.db, "UPDATE recent_changes SET at=unixepoch()-86401")
	if len(fresh()) != 0 {
		t.Fatal("stale guest changes")
	}
}
