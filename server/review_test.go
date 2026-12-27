package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func reviewFixture(t *testing.T, docs []Document, events []Event) *App {
	t.Helper()
	a := testApp(t)
	if w := call(a, "PUT", "admin/config", pack(patch{Config: defaults(), Key: "example"}), a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	for _, d := range docs {
		if err := a.ingest(findGame(d.Game), []Document{d}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.db.Exec("UPDATE docs SET state='ai'"); err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if _, err := a.db.Exec("INSERT INTO events VALUES(?,?,?,0,?)", e.ID, e.Doc, pack(e), now()); err != nil {
			t.Fatal(err)
		}
	}
	return a
}
func reviewReply(result string) *http.Response {
	return reply(200, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":`+pack(result)+`}]}]}`)
}

func TestCrossAnnouncementProjection(t *testing.T) {
	cal := Document{Game: "endfield", ID: "endfield-c", Title: "「新芽」版本日历", Reference: "2026-12-01", Images: []string{"https://web.hycdn.cn/upload/image/p.jpg"}}
	news := Document{Game: cal.Game, ID: "endfield-n", Title: "「新芽」版本更新说明", Text: "■ 更新维护时间 2026/12/05 06:00 - 12:00 ■ 全新活动 1.「漫野探奇」签到活动 · 活动时间：「新芽」版本更新后 - 2027/01/04 11:59"}
	poster := Event{Game: cal.Game, ID: "date", Doc: cal.ID, Title: "漫野探奇", Kind: "event", Start: "2026-12-05", Evidence: "12.05", Tentative: true, Method: "ai"}
	patchDay := Event{Game: cal.Game, ID: "patch", Doc: news.ID, Kind: "version", Title: "维护", Start: "2026-12-05T06:00:00+08:00", Evidence: "2026/12/05 06:00 - 12:00", Method: "ai"}
	target := Event{Game: cal.Game, ID: "full", Doc: news.ID, Kind: "event", Title: "「漫野探奇」签到活动", End: "2027-01-04T11:59:00+08:00", Evidence: "活动时间：「新芽」版本更新后 - 2027/01/04 11:59", Method: "ai"}
	a := reviewFixture(t, []Document{cal, news}, []Event{poster, patchDay, target})
	calls := 0
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "official_matches") || !strings.Contains(string(raw), news.Title) || strings.Contains(string(raw), "example") {
			t.Fatal("wrong review input")
		}
		return reviewReply(`{"matches":[0]}`), nil
	})
	for range 2 {
		if err := a.reviewPending(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	got, err := a.allEvents()
	if err != nil || calls != 1 || len(got) != 2 || got[0].ID != "full" || !got[0].owns("date") || got[0].Start != poster.Start || got[0].End != target.End || got[0].Tentative || len(got[0].Checks) != 2 {
		t.Fatalf("bad projection %v, %v, %v", calls, err, got)
	}
	if d := call(a, "GET", "events/date", "", ""); d.Code != 200 || !strings.Contains(d.Body.String(), `"id":"full"`) {
		t.Fatal(d.Body.String())
	}
	if d := call(a, "GET", "admin/docs/"+cal.ID, "", a.admin); d.Code != 200 || !strings.Contains(d.Body.String(), `"effective":{"date":`) || !strings.Contains(d.Body.String(), `"tentative":true`) {
		t.Fatal(d.Body.String())
	}
	p := Prefs{Overrides: map[string]bool{"date": true}, CalendarAlarms: true}
	body := calendarBody(got, p, "")
	if strings.Contains(body, "DTSTART:20261204T220000Z") || !strings.Contains(body, "DTSTART;VALUE=DATE:20261205") || !strings.Contains(body, "DTSTART:20270104T035900Z") || strings.Count(body, "BEGIN:VALARM") != 1 {
		t.Fatal(body)
	}
	p.Completed = map[string]bool{"date": true}
	if !p.completed(got[0]) || strings.Contains(calendarBody(got, p, ""), "VALARM") {
		t.Fatal("alias completion lost")
	}
	news.Text = strings.ReplaceAll(news.Text, "12/05", "12/06")
	if err = a.ingest(findGame(cal.Game), []Document{news}); err != nil {
		t.Fatal(err)
	}
	got, err = a.allEvents()
	if err != nil || len(got) != 3 || !got[0].Tentative {
		t.Fatal("stale link", got, err)
	}
}

func TestReviewBlindAndDatePrecision(t *testing.T) {
	d := Document{ID: "ak-n", Game: "ak", Title: "签到", Images: []string{"https://web.hycdn.cn/upload/image/p.png"}, Reference: "2026-12-01"}
	e := Event{ID: "ak-day", Doc: d.ID, Game: d.Game, Kind: "event", Title: "冬日签到", Start: "2026-12-22", End: "2026-12-31", Evidence: "12.22–12.31", Method: "ai", Tentative: true}
	a := reviewFixture(t, []Document{d}, []Event{e})
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) { return reply(200, "\x89PNG\r\n\x1a\n"), nil })
	calls := 0
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "12.22") || strings.Contains(string(raw), "12-22") || !strings.Contains(string(raw), "data:image/png") {
			t.Fatal("not blind")
		}
		return reviewReply(`{"events":[{"title":"冬日签到","kind":"event","start":"12.22","end":"12.31","evidence":"12.22–12.31"}]}`), nil
	})
	for range 2 {
		if err := a.reviewPending(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ev, err := a.allEvents()
	if err != nil || calls != 1 || len(ev) != 1 || ev[0].Tentative || !ev[0].ImageVerified || exactTime(ev[0]) {
		t.Fatal(ev, err, calls)
	}
	rule := Rule{Types: []string{"event"}, Before: 60, Last: 60}
	p := Prefs{Games: map[string]Rule{"ak": rule}, CalendarAlarms: true}
	body := calendarBody(ev, p, "")
	if !strings.Contains(body, "DTEND;VALUE=DATE:20270101") || strings.Contains(body, "VALARM") || len(reminders(ev[0], rule, time.Now())) > 0 {
		t.Fatal(body)
	}
	p.CalendarMode = "end"
	if b := calendarBody(ev, p, ""); !strings.Contains(b, "DTSTART;VALUE=DATE:20261231") || strings.Count(b, "BEGIN:VEVENT") != 1 {
		t.Fatal(b)
	}
}

func TestReviewGuardsAndCache(t *testing.T) {
	d := Document{ID: "zzz-p", Game: "zzz", Images: []string{"https://sdk-webstatic.mihoyo.com/ann/test.png"}}
	ref := Document{ID: "zzz-n", Game: "zzz", Title: "版本公告", Text: "• 欢迎派对 活动时间：2026/12/19 10:00 ~ 2026/12/25 04:00"}
	e := Event{ID: "a", Game: d.Game, Doc: d.ID, Kind: "event", Title: "欢迎派对", Start: "2026-12-19T10:00:00+08:00", End: "2026-12-25T04:00:00+08:00", Tentative: true, Method: "ai"}
	a := reviewFixture(t, []Document{d, ref}, []Event{e})
	ctx := context.Background()
	replies := []string{`{"matches":[-1]}`, `{"matches":[0,0]}`, `{"matches":[5]}`, `{"matches":[]}`}
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if len(replies) == 0 {
			t.Fatal("re-billed negative decision")
		}
		s := replies[0]
		replies = replies[1:]
		return reviewReply(s), nil
	})
	for range 3 {
		if err := a.reviewPending(ctx); err == nil {
			t.Fatal("accepted forged match")
		}
	}
	for range 2 {
		if err := a.reviewPending(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got, err := a.allEvents()
	if err != nil || len(got) != 1 || !got[0].Tentative || got[0].ReviewNote == "" {
		t.Fatal(got, err)
	}
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if _, err := a.db.Exec("UPDATE docs SET hash='new' WHERE id='zzz-n'"); err != nil {
			t.Fatal(err)
		}
		return reviewReply(`{"matches":[0]}`), nil
	})
	a.db.Exec("UPDATE events SET sequence=sequence+1")
	if err = a.reviewPending(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ = a.allEvents()
	if !got[0].Tentative {
		t.Fatal("accepted a stale response")
	}
}

func TestDuplicateBoundariesAndExplicitReset(t *testing.T) {
	main := Event{ID: "a", Doc: "ak-n", Game: "ak", Kind: "event", Title: "【忒斯特收藏】系列，限时复刻上架", Start: "2026-12-23T20:30:00+08:00", End: "2027-01-20T03:59:00+08:00", Method: "ai"}
	label := main
	label.ID, label.Doc, label.Title, label.Tentative = "b", "ak-p", "「忒斯特收藏」系列限时复刻", true
	variants := []Event{main, main, main, main, main}
	variants[0].Title = "【忒斯特收藏】系列，新装限时上架"
	variants[1].Start = "2026-12-23T20:31:00+08:00"
	variants[2].Game = "endfield"
	variants[3].Kind = "banner"
	variants[4].Cancelled = true
	out := publicSchedules(append(variants, label, main))
	if len(out) != 6 {
		t.Fatal(out)
	}
	src := bulletin{Document: Document{ID: "brief", Game: "roco", Title: "S6赛季快报"}, hash: "a"}
	ref := bulletin{Document: Document{ID: "notes", Game: "roco", Title: "S6赛季更新"}, hash: "b"}
	ev := Event{Game: "roco", Kind: "event", Title: "传说精灵战", Summary: "S3赛季传说精灵战返场", Start: "2027-01-25", End: "2027-03-10"}
	detail := Event{Game: "roco", Kind: "event", Doc: ref.ID, ID: "table", Title: "S3赛季传说精灵战返场", Start: "2027-01-25T04:00:00+08:00", End: "2027-03-11T03:59:00+08:00", Evidence: "01.25 04:00–03.11 03:59", ImageVerified: true}
	task := reviewTask{ev: ev, src: src}
	task.compareEvent(ref, detail)
	if len(task.pairs) != 1 {
		t.Fatal("missing eligible detail")
	}
	detail.End = "2027-03-11T04:00:00+08:00"
	task.compareEvent(ref, detail)
	if len(task.pairs) != 1 {
		t.Fatal("different date accepted")
	}
}

func TestBannerOverviewRequiresCompleteCoverage(t *testing.T) {
	row := Event{ID: "overview", Game: "sr", Doc: "sr-1", Kind: "banner", Title: "「星星」「远山」限时UP!", Start: "2026-12-02", End: "2026-12-26", Tentative: true}
	a := Event{ID: "a", Game: "sr", Doc: "sr-2", Kind: "banner", Title: "星星与长夜", End: "2026-12-26T03:59:00+08:00", Evidence: "4.8版本更新后 - 2026/12/26 03:59"}
	b := a
	b.ID, b.Title = "b", "另一池"
	list := publicSchedules([]Event{row, a, b})
	if len(list) != 3 {
		t.Fatal("missing banner was assumed to be present")
	}
	b.Title = "远山与微风"
	list = publicSchedules([]Event{row, a, b})
	if len(list) != 2 || !list[0].owns(row.ID) || list[1].owns(row.ID) {
		t.Fatal(list)
	}
	b.End = "2026-12-26T04:59:00+08:00"
	if len(publicSchedules([]Event{row, a, b})) != 3 {
		t.Fatal("different end times combined")
	}
}

func TestPermanentStoryNeverPublishesPromotionalExpiry(t *testing.T) {
	d := Document{Game: "sr", ID: "sr-p", Title: "版本概览", Images: []string{"https://sdk-webstatic.mihoyo.com/ann/test.png"}}
	ref := Document{Game: d.Game, ID: "sr-n", Title: "4.8版本更新说明", Text: "■更新时间 2026/12/23 06:00 ■开拓续闻「晨曦之旅」 开放时间：4.8版本更新后永久开放"}
	start := Event{ID: "ver", Game: d.Game, Doc: ref.ID, Kind: "version", Start: "2026-12-23T06:00:00+08:00", Evidence: "2026/12/23 06:00", Method: "ai"}
	e := Event{ID: "a", Game: d.Game, Doc: d.ID, Kind: "event", Title: "晨曦之旅", Start: "2026-12-23", End: "2027-02-01", Tentative: true, Method: "ai", Evidence: "12.23–02.01"}
	a := reviewFixture(t, []Document{d, ref}, []Event{e, start})
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return reviewReply(`{"matches":[0]}`), nil
	})
	if err := a.reviewPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	events, err := a.allEvents()
	if err != nil || len(events) != 2 || events[0].End != "" || events[0].Tentative || events[0].Start != e.Start || !strings.Contains(events[0].Evidence, "永久开放") {
		t.Fatal(events, err)
	}
	stored, err := fetchEvents(a.db, "WHERE id='a'")
	if err != nil || !stored[0].Tentative || stored[0].End != e.End {
		t.Fatal("raw data was modified")
	}
}

func TestCrossCheckOptOutAndBudget(t *testing.T) {
	d := Document{Game: "ak", ID: "ak-p", Title: "试验", Images: []string{"https://web.hycdn.cn/upload/image/p.png"}}
	e := Event{ID: "p", Doc: d.ID, Game: d.Game, Title: "签到试验", Kind: "event", Start: "2026-12-05", Method: "ai", Tentative: true}
	a := reviewFixture(t, []Document{d}, []Event{e})
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) { t.Fatal("disabled or over budget"); return nil, nil })
	c, err := a.config()
	if err != nil {
		t.Fatal(err)
	}
	c.CrossCheck = false
	if w := call(a, "PUT", "admin/config", pack(patch{Config: c}), a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if err := a.reviewPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	c, err = a.config()
	if err != nil || c.CrossCheck {
		t.Fatal("review switch was not persisted")
	}
	c.CrossCheck = true
	c.Daily = 1
	if w := call(a, "PUT", "admin/config", pack(patch{Config: c}), a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if !a.reserve(1) {
		t.Fatal("usage")
	}
	if err := a.reviewPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sqlCount(t, a, "schedule_reviews") != 0 {
		t.Fatal("billed after opt-out")
	}
}

func TestReviewTrialChecksActualCalendarSegment(t *testing.T) {
	for _, name := range []string{"小刻 · 作战演练", "小刻 · 特许寻访"} {
		t.Run(name, func(t *testing.T) {
			cal := Document{ID: "endfield-c", Game: "endfield", Title: "「新芽」版本日历", Images: []string{"https://web.hycdn.cn/upload/image/cal.png"}, Reference: "2026-11-01"}
			notes := Document{ID: "endfield-n", Game: cal.Game, Title: "「新芽」版本更新说明", Text: "■ 更新维护时间 2026/11/25 06:00 ■ 全新寻访 1.「晨风」特许寻访 · 开放时间：「新芽」版本更新后 - 2026/12/23 11:59 · 特许寻访开放期间，还将开放6星干员【小刻】的「作战演练」干员试用活动。"}
			label := Event{ID: "day", Game: cal.Game, Doc: cal.ID, Title: "小刻", Kind: "event", Method: "ai", Start: "2026-11-25", Evidence: "11.25", Tentative: true}
			anchor := Event{ID: "maint", Game: cal.Game, Doc: notes.ID, Title: "版本维护", Kind: "version", Start: "2026-11-25T06:00:00+08:00", Evidence: "2026/11/25 06:00", Method: "ai"}
			a := reviewFixture(t, []Document{cal, notes}, []Event{label, anchor})
			trace := parseTrace{Sections: true, Reads: []*modelRead{{Page: 3, Candidates: []aiCandidate{{suggestion: suggestion{Title: label.Title}, Valid: true}}}}}
			if _, err := a.db.Exec("INSERT INTO doc_history(doc,at,state,trace,note) VALUES(?,?,?,?,'')", cal.ID, now(), "ai", pack(trace)); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 48, 2600))); err != nil {
				t.Fatal(err)
			}
			a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) { return reply(200, buf.String()), nil })
			called := false
			a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
				called = true
				raw, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(raw), "data:image/jpeg") || strings.Contains(string(raw), "11.25") || strings.Contains(string(raw), "作战演练") {
					t.Fatal("label was supplied to model or whole image used")
				}
				return reviewReply(`{"events":[{"kind":"event","title":` + pack(name) + `,"start":"11.25","end":"","evidence":"11.25","summary":""}]}`), nil
			})
			if err := a.reviewPending(context.Background()); err != nil {
				t.Fatal(err)
			}
			ev, err := a.allEvents()
			if err != nil || !called || len(ev) != 2 || (name == "小刻 · 作战演练") == ev[0].Tentative {
				t.Fatalf("missing or incorrect segment result %v: %v %v", called, ev, err)
			}
		})
	}
}

func TestDeadlineOnlyAndModeStart(t *testing.T) {
	brief := Event{ID: "preview", Doc: "brief", Game: "roco", Title: "共绘祈愿", Kind: "event", Start: "2026-12-31", End: "2027-03-11T04:00:00+08:00", Method: "ai"}
	notes := brief
	notes.ID, notes.Doc, notes.Start, notes.End = "full", "patch", "", "2027-03-11T03:59:00+08:00"
	if ev := publicSchedules([]Event{brief, notes}); len(ev) != 1 || ev[0].ID != "full" || !ev[0].owns("preview") {
		t.Fatal(ev)
	}
	a := Event{ID: "main", Doc: "version", Game: "endfield", Title: "「趣味游乐」趣味活动", Kind: "event", Start: "2026-12-16T12:00:00+08:00", Evidence: "活动时间 2026/12/16 12:00 - 版本更新维护前"}
	b := a
	b.Doc, b.ID, b.Title, b.Evidence = "notice", "first", "趣味游乐（巫数乱斗）", "「巫数乱斗」开放时间：2026/12/16 12:00"
	c := b
	c.ID, c.Title, c.Start, c.Evidence = "later", "趣味游乐（环带斗牌）", "2026-12-23T04:00:00+08:00", "「环带斗牌」开放时间：2026/12/23 04:00"
	got := publicSchedules([]Event{a, b, c})
	if len(got) != 2 || !got[0].owns(b.ID) || !strings.Contains(got[0].Title, "巫数乱斗") || got[1].ID != c.ID {
		t.Fatal(got)
	}
}

func TestSameDayDifferentClocksBlockBlindVerification(t *testing.T) {
	e := Event{Game: "zzz", Doc: "p", Kind: "event", Title: "夏日签到", Start: "2027-04-22T10:00:00+08:00", End: "2027-05-01T04:00:00+08:00", Tentative: true}
	v := e
	v.ID, v.Doc, v.Start, v.Tentative = "other", "n", "2027-04-22T10:30:00+08:00", false
	docs := map[string]bulletin{"p": {Document: Document{Game: e.Game, ID: "p"}, hash: "p"}, "n": {Document: Document{Game: e.Game, ID: "n"}, hash: "n"}}
	if !makeTask(e, docs, []Event{v}).blocked || sameSpelling("夏日签到第一期", "夏日签到第二期") {
		t.Fatal("confirmed conflict was ignored")
	}
	v.Start = "2027-04-22"
	if makeTask(e, docs, []Event{v}).blocked {
		t.Fatal("date-only precision incorrectly rejected")
	}
}
