package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fixtures use the public field names, data types and ID formats of each
// publisher. Fail on accidental requests to arbitrary URLs in a feed.
func collectFixture(t *testing.T, game string, routes map[string]string) []Document {
	t.Helper()
	g := findGame(game)
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		body, ok := routes[r.URL.String()]
		if !ok {
			t.Errorf("unexpected URL %s", r.URL)
			return reply(404, ""), nil
		}
		return reply(200, body), nil
	})}
	docs, err := g.collect(context.Background(), client, g)
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

func TestPlanetSchedule(t *testing.T) {
	docs := collectFixture(t, "planet", map[string]string{planetList: `{"retcode":0,"data":{"list":[
	{"iInfoId":1,"sTitle":"概率公示","sContent":"公示"},
	{"iInfoId":12,"sTitle":"「星海唤舟」限时上新","dtStartTime":"2026-12-04 09:00:00","sExt":"{\"image\":[{\"url\":\"https://fastcdn.mihoyo.com/c.png\"}]}","sContent":"<p>2026年12月4日 公测开服后 - 2027年1月13日 5:59:59</p>"}
	]}}`})
	if len(docs) != 1 || docs[0].ID != "planet-n12" || docs[0].Reference != "2026-12-04" || docs[0].Cover == "" {
		t.Fatal(docs)
	}
	a := testApp(t)
	first := runNotice(t, a, docs[0])
	if first.Start != "" || first.End != "2027-01-13T05:59:59+08:00" || first.Kind != "banner" {
		t.Fatal(first)
	}
	docs[0].Text = strings.Replace(docs[0].Text, "13日", "17日", 1)
	second := runNotice(t, a, docs[0])
	if second.ID != first.ID || second.Sequence != 1 || second.End == first.End {
		t.Fatal(second)
	}
}

func TestRocoNews(t *testing.T) {
	detail := `var searchObj={"status":0,"msg":{"iNewsId":"52","sTitle":"赛季版本更新公告","sIdxTime":"2026-12-24 19:00:00","sIMG":"//static.gametalk.qq.com/image/467/head.jpg","sContent":"<p><img src=\"//static.gametalk.qq.com/image/467/a.jpg\" /><img src=\"https://static.gametalk.qq.com/image/468/b.jpg\" /><img src=\"https://static.gametalk.qq.com/image/467/a.jpg\"/></p>"}};`
	docs := collectFixture(t, "roco", map[string]string{
		rocoList:          `{"status":0,"msg":{"result":[{"iNewsId":"52","sTitle":"版本更新公告"},{"iNewsId":"53","sTitle":"违规处罚公告"},{"iNewsId":"56","sRedirectURL":"https://example.org"},{"iNewsId":"../52"},{"iNewsId":"54"}]}}`,
		rocoDetail + "52": detail, rocoDetail + "54": "{}",
	})
	if len(docs) != 1 || docs[0].Text != "" || len(docs[0].Images) != 1 || docs[0].Cover != "https://static.gametalk.qq.com/image/467/head.jpg" || docs[0].Reference != "2026-12-24" {
		t.Fatal(docs)
	}
	for _, raw := range []string{detail + "alert(1)", strings.Replace(detail, `"52"`, `"55"`, 1)} {
		if rocoArticle([]byte(raw), "52", findGame("roco")).ID != "" {
			t.Fatal("accepted incorrect article")
		}
	}
}

func TestArknightsBulletinsAndUpdates(t *testing.T) {
	index := `e:["$","article",null,{"initialData":{"LATEST":{"list":[{"cid":"8","title":"12月24日闪断更新公告","displayTime":1798050000},{"cid":"9","title":"重复的活动"}]}}}]`
	docs := collectFixture(t, "ak", map[string]string{
		akBulletin + "List?target=IOS": `{"code":0,"status":0,"data":{"list":[{"cid":"0001","category":1},{"cid":"2","category":4},{"cid":"3","category":2}]}}`,
		akBulletin + "/0001":           `{"data":{"cid":"0001","title":"活动\\n开启","header":"新年寻访","content":"<p>活动时间：12月23日 20:30 - 2027年01月02日 03:59</p>","displayTime":"2026-12-23"}}`,
		akBulletin + "/2":              `{"data":{"cid":"2","title":"跨年\\n限时寻访","bannerImageUrl":"https://web.hycdn.cn/announce/images/test.png"}}`,
		akNews:                         "<script>self.__next_f.push([1," + pack(index) + "])</script>",
		akNews + "/8":                  `<script>无关</script><p>计划将于2026年12月24日04:20 ~ 04:30期间进行服务器闪断更新</p>`,
	})
	if len(docs) != 3 || docs[0].ID != "ak-n0001" || docs[1].Title != "跨年 限时寻访" || len(docs[1].Images) != 1 || docs[2].ID != "ak-w8" || strings.Contains(docs[2].Text, "无关") {
		t.Fatal(docs)
	}
	a := testApp(t)
	if ev := runNotice(t, a, docs[0]); ev.Kind != "banner" || ev.Start != "2026-12-23T20:30:00+08:00" || ev.End != "2027-01-02T03:59:00+08:00" {
		t.Fatal(ev)
	}
	if ev := runNotice(t, a, docs[2]); ev.Kind != "version" || ev.Start != "2026-12-24T04:20:00+08:00" || ev.End != "" {
		t.Fatal(ev)
	}
}

func TestEndfieldTimeAndCalendar(t *testing.T) {
	docs := collectFixture(t, "endfield", map[string]string{endfieldList: `{"code":0,"data":{"list":[
	{"cid":"1","title":"版本说明","header":"版本更新说明","startAt":1798050000,"data":{"html":"■ 更新维护时间 2026/11/25 06:00 - 2026/11/25 12:00（UTC+8）"}},
	{"cid":"2","title":"重构寻访","data":{"html":"▼//开放时间 2026/12/16 12:00（服务器时间） - 版本更新维护前"}},
	{"cid":"3","title":"日历","data":{"url":"https://web.hycdn.cn/upload/image/p.png"}}
	]}}`})
	if len(docs) != 3 || docs[0].Reference == "" || len(docs[2].Images) != 1 {
		t.Fatal(docs)
	}
	a := testApp(t)
	if ev := runNotice(t, a, docs[0]); ev.Kind != "version" || ev.Start != "2026-11-25T06:00:00+08:00" || ev.End != "" {
		t.Fatal(ev)
	}
	ev := runNotice(t, a, docs[1])
	if ev.Kind != "banner" || ev.Start != "2026-12-16T12:00:00+08:00" || ev.End != "" {
		t.Fatal(ev)
	}
	p := Prefs{Games: map[string]Rule{"endfield": {Types: []string{"banner"}}}}
	if !strings.Contains(calendarBody([]Event{ev}, p, ""), "DTSTART:20261216T040000Z") {
		t.Fatal("missing known start")
	}
	p.CalendarMode = "end"
	if strings.Contains(calendarBody([]Event{ev}, p, ""), "BEGIN:VEVENT") {
		t.Fatal("invented end date")
	}
}

func TestGallerySplitAndResume(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 100, 4200)), nil); err != nil {
		t.Fatal(err)
	}
	parts, mime, err := posterParts(buf.Bytes(), "image/jpeg")
	if err != nil || mime != "image/jpeg" || len(parts) != 3 {
		t.Fatal(len(parts), mime, err)
	}
	h := 0
	for _, b := range parts {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width != 100 || cfg.Height > 1830 {
			t.Fatal(cfg, err)
		}
		h += cfg.Height
	}
	if h != 4200+260 {
		t.Fatalf("bad overlap %d", h)
	}
	a := testApp(t)
	ctx := context.Background()
	d := Document{Game: "roco", ID: "roco-n7", Title: "公告"}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		d.Images = append(d.Images, "https://static.gametalk.qq.com/image/467/"+id+".jpg")
	}
	if e := a.ingest(findGame(d.Game), []Document{d}); e != nil {
		t.Fatal(e)
	}
	a.media.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, buf.String()), nil })
	calls := 0
	a.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 8 {
			return reply(503, ""), nil
		}
		return reply(200, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"events\":[]}"}]}]}`), nil
	})
	cfg := defaults()
	if _, e := a.extract(ctx, cfg, d); e == nil || calls != 8 {
		t.Fatal(calls, e)
	}
	var trace parseTrace
	if _, e := a.extractWithTrace(ctx, cfg, d, &trace); e != nil || calls != 10 || !slices.Equal(trace.CachedPages, []int{1, 2, 3, 4, 5, 6, 7}) || len(trace.Reads) != 2 || trace.Reads[1].Page != 9 || trace.Reads[1].Images != 3 {
		t.Fatal(e, calls, trace)
	}
	d.ImageRevision++
	if _, e := a.extract(ctx, cfg, d); e != nil || calls != 19 {
		t.Fatal("reused stale page", calls, e)
	}
}

func TestPrintedDatesAndRelativeEdges(t *testing.T) {
	d := Document{Game: "planet", Title: "转转乐", Text: "活动时间：即日起-2026年12月25日上午10:00"}
	s := suggestion{Kind: "event", Title: "转转乐", Start: "即日起", End: "2026年12月25日上午10:00", Evidence: d.Text}
	ev, ok := validateSuggestion(d, s, false)
	if !ok || ev.Start != "" || ev.End != "2026-12-25T10:00:00+08:00" {
		t.Fatal(ev)
	}
	if v := rules(d); len(v) != 1 || v[0].Start != "" || v[0].End != ev.End {
		t.Fatal(v)
	}
	s.End = "2026年12月25日"
	if _, ok = validateSuggestion(d, s, false); ok {
		t.Fatal("accepted a truncated clock")
	}
	if timestamp("2027年1月1日下午3:20", "") != "2027-01-01T15:20:00+08:00" || timestamp("2027年1月1日下午17:20", "") != "" {
		t.Fatal("invalid 12-hour clock")
	}
	d = Document{Game: "ak", Reference: "2026-12-23"}
	s = suggestion{Kind: "event", Title: "冬日活动", Start: "12/23 20:30", End: "01/20 03:59", Evidence: "12/23 [20:30] 开始 二零二七 [03:59] 01/20 结束"}
	if ev, ok = validateSuggestion(d, s, true); !ok || !ev.Tentative || ev.Start != "2026-12-23T20:30:00+08:00" || ev.End != "2027-01-20T03:59:00+08:00" || ev.Evidence != s.Evidence {
		t.Fatal(ev)
	}
	s.End = "01/20 03:58"
	if _, ok = validateSuggestion(d, s, true); ok {
		t.Fatal("accepted wrong poster time")
	}
}

func TestConcurrentRevisionClaim(t *testing.T) {
	a := testApp(t)
	if call(a, "PUT", "admin/config", pack(patch{Config: defaults(), Key: "fixture"}), a.admin).Code != 200 {
		t.Fatal("setup failed")
	}
	ctx := context.Background()
	first := notice()
	g := findGame(first.Game)
	if err := a.ingest(g, []Document{first}); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	a.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		wait := false
		once.Do(func() { wait = true })
		if wait {
			entered <- struct{}{}
			<-release
		}
		return reply(200, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"events\":[]}"}]}]}`), nil
	})
	done := make(chan error, 1)
	go func() { _, e := a.process(ctx); done <- e }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("worker stalled")
	}
	first.Text = strings.Replace(first.Text, "04/10", "04/12", 1)
	other := notice()
	other.ID = "ys-n999"
	if err := a.ingest(g, []Document{first, other}); err != nil {
		t.Error(err)
	}
	if ok, err := a.process(ctx); err != nil || !ok {
		t.Error("second job blocked", err)
	}
	if ok, err := a.process(ctx); err != nil || ok {
		t.Error("re-claimed active article", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if ok, err := a.process(ctx); err != nil || !ok {
		t.Fatal("revision never claimed", err)
	}
	if events, err := fetchEvents(a.db, "WHERE doc=?", first.ID); err != nil || len(events) != 1 || events[0].End != "2091-04-12T18:00:00+08:00" {
		t.Fatal(err, events)
	}
}

func TestDifferentPosterDates(t *testing.T) {
	if got := timestamp("2026年12月31日24:00", ""); got != "2027-01-01T00:00:00+08:00" {
		t.Fatal(got)
	}
	for _, bad := range []string{"2026年12月31日24:01", "2026/02/29 24:00", "2026/12/20 24:00:01"} {
		if timestamp(bad, "") != "" {
			t.Fatal("invalid midnight accepted", bad)
		}
	}
	d := Document{Game: "roco", Reference: "2026-12-20"}
	for _, start := range []string{"2026年12月31日版本更新后", "2026年12月31日更新完成后", "2026年12月31日更新维护后"} {
		s := suggestion{Title: "联动", Kind: "event", Start: start, End: "2027年1月29日 04:00", Evidence: start + " 至 2027年1月29日 04:00"}
		v, ok := validateSuggestion(d, s, true)
		if !ok || !v.Tentative || v.Start != "" || v.End != "2027-01-29T04:00:00+08:00" {
			t.Fatal(start, v)
		}
	}
	d = Document{Game: "ak", Text: "计划将于2026年12月02日06:00 ~ 12:00进行维护"}
	v, ok := validateSuggestion(d, suggestion{Title: "维护", Kind: "version", Start: "2026年12月02日06:00", End: "12:00", Evidence: d.Text}, false)
	if !ok || v.Start != "2026-12-02T06:00:00+08:00" || v.End != "" {
		t.Fatal(v)
	}
}

func TestRuleSaleWindows(t *testing.T) {
	dates := "2027/01/01 10:00 ~ 2027/01/11 03:59"
	for _, d := range []Document{
		{Game: "ak", Title: "组合包说明", Text: "活动时间：" + dates},
		{Game: "ak", Title: "新年庆典", Text: "售卖时间：" + dates},
	} {
		if len(rules(d)) != 0 {
			t.Fatal("bundle window became a schedule")
		}
	}
	pass := rules(Document{Game: "planet", Title: "沐雪季旅行季卡上线说明", Text: "活动时间：" + dates})
	if len(pass) != 1 || pass[0].Title != "沐雪季旅行季卡购买期" {
		t.Fatal(pass)
	}
}

func TestScheduleOverlaps(t *testing.T) {
	first := Event{Game: "ak", Doc: "ak-1", Kind: "banner", Title: "【跨年·同心】限时寻访即将开启", Start: "2027-01-01T00:00:00+08:00", End: "2027-01-10T03:59:00+08:00", Method: "ai"}
	poster := first
	poster.Title, poster.Doc = "跨年·同心", "ak-2"
	other := poster
	other.Title = "跨年·中坚"
	fallback := first
	fallback.Kind, fallback.Method, fallback.Title = "event", "rules", "春节活动说明"
	if ev := publicSchedules([]Event{first, poster, other, fallback}); len(ev) != 2 {
		t.Fatal(ev)
	}
	label := Event{Game: "endfield", Doc: "endfield-1", Title: "理智补给", Kind: "event", Start: "2027-01-01", Tentative: true, Method: "ai"}
	rich := label
	rich.Start, rich.Tentative, rich.Title = "2027-01-01T04:00:00+08:00", false, "「理智补给」限时活动（第一阶段）"
	second := label
	second.Start = "2027-01-12"
	if ev := publicSchedules([]Event{rich, label, second}); len(ev) != 2 || ev[0].Tentative || ev[1].Start != second.Start {
		t.Fatal(ev)
	}
	announcement := Event{Game: "roco", Kind: "event", Title: "赛季", End: "2027-03-11T03:59:00+08:00", Method: "ai"}
	preview := announcement
	preview.End = "2027-03-11T04:00:00+08:00"
	if ev := publicSchedules([]Event{preview, announcement}); len(ev) != 1 || ev[0].End != announcement.End {
		t.Fatal(ev)
	}
	preview.End = "2027-03-11T04:10:00+08:00"
	if ev := publicSchedules([]Event{preview, announcement}); len(ev) != 2 {
		t.Fatal("combined different times")
	}
}

func TestCalendarGraphic(t *testing.T) {
	a := testApp(t)
	d := Document{ID: "endfield-n1", Game: "endfield", Title: "春季版本日历", Reference: "2027-01-10", Images: []string{"https://web.hycdn.cn/upload/image/calendar.jpg"}}
	if err := a.ingest(findGame("endfield"), []Document{d}); err != nil {
		t.Fatal(err)
	}
	var poster bytes.Buffer
	if err := jpeg.Encode(&poster, image.NewGray(image.Rect(0, 0, 1100, 1640)), nil); err != nil {
		t.Fatal(err)
	}
	a.media.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, poster.String()), nil })
	a.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		result := `{"events":[{"title":"测试活动","kind":"event","start":"01.01","end":"","summary":"","evidence":"01.01"}]}`
		return reply(200, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":`+pack(result)+`}]}]}`), nil
	})
	var trace parseTrace
	events, e := a.extractWithTrace(context.Background(), defaults(), d, &trace)
	if e != nil || len(trace.Reads) != 2 || !trace.Sections || trace.Reads[1].Page != 2 || len(events) != 1 || !events[0].Tentative || events[0].Start != "2027-01-01" || events[0].End != "" {
		t.Fatal(events, trace, e)
	}
}
