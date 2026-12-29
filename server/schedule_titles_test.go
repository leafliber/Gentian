package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScheduleNameDoesNotAnnounceTheWrongEdge(t *testing.T) {
	for _, tc := range []struct{ kind, headline, want string }{
		{"banner", "现实之上六百米 复刻寻访开启", "现实之上六百米 · 复刻寻访"},
		{"banner", "现实之上六百米 复刻寻访即将结束！", "现实之上六百米 · 复刻寻访"},
		{"banner", "跨年欢庆·中坚 限时寻访开启", "跨年欢庆·中坚 · 限时寻访"},
		{"banner", "跨年欢庆·中坚·限时寻访开启", "跨年欢庆·中坚 · 限时寻访"},
		{"banner", "「赤獠申领」重构申领1开放", "「赤獠申领」 · 重构申领1"},
		{"event", "SideStory「未许之地」限时复刻开启", "SideStory「未许之地」 · 限时复刻"},
		{"event", "「夏日」即将开启 · 第二阶段", "「夏日」 · 第二阶段"},
		{"event", "夏日 · 结束", "夏日"},
		{"event", "二相乐园游梦记 · 常驻开放", "二相乐园游梦记 · 常驻开放"},
		{"event", "收容，从骰开始", "收容，从骰开始"},
		{"event", "故事还未结束", "故事还未结束"},
		{"event", "「开启新世界」", "「开启新世界」"},
		{"event", "即将结束", "即将结束"},
		{"version", "维护结束", "维护结束"},
	} {
		if got := scheduleTitle(tc.kind, tc.headline); got != tc.want || scheduleTitle(tc.kind, got) != got {
			t.Errorf("%q => %q, want %q", tc.headline, got, tc.want)
		}
	}
}

func TestScheduleDisplayKeepsTheOriginalNoticeAndDates(t *testing.T) {
	const title = "现实之上六百米 复刻寻访开启"
	const want = "现实之上六百米 · 复刻寻访"
	d := Document{Game: "ak", ID: "ak-n4832", Title: title, Text: "寻访时间 2026/12/16 16:00 - 2026/12/30 03:59"}
	e := Event{ID: "recruit", Game: d.Game, Doc: d.ID, Kind: "banner", Title: title, Start: "2026-12-16T16:00:00+08:00", End: "2026-12-30T03:59:00+08:00", Method: "ai"}
	a := reviewFixture(t, []Document{d}, []Event{e})
	var events []Event
	if err := json.Unmarshal(call(a, "GET", "events", "", "").Body.Bytes(), &events); err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	var detail struct {
		Title string
		Event Event
	}
	if err := json.Unmarshal(call(a, "GET", "events/"+e.ID, "", "").Body.Bytes(), &detail); err != nil || detail.Title != title {
		t.Fatal(detail, err)
	}
	for _, item := range []Event{events[0], detail.Event} {
		if item.Title != want || item.SourceTitle != title || item.Start != e.Start || item.End != e.End || item.ID != e.ID {
			t.Fatal(item)
		}
	}
	if stamp(e).forDisplay().Title != want {
		t.Fatal("change summary kept announcement action")
	}
	stored, err := fetchEvents(a.db, "WHERE id=?", e.ID)
	if err != nil || len(stored) != 1 || stored[0].Title != title {
		t.Fatal("stored title changed", err)
	}
	p := Prefs{Games: map[string]Rule{"ak": {Types: []string{"banner"}}}, CalendarMode: "both"}
	for _, dateOnly := range []bool{false, true} {
		if dateOnly {
			e.Start, e.End = e.Start[:10], e.End[:10]
		}
		body := strings.ReplaceAll(calendarBody([]Event{e}, p, a.origin), "\r\n ", "")
		for _, label := range []string{"开始", "截止"} {
			if !strings.Contains(body, "SUMMARY:明日方舟 · "+want+" · "+label+"\r\n") {
				t.Fatal(body)
			}
		}
	}
}
