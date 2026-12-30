package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func taskTime(raw string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", raw, cn)
	if err != nil {
		panic(err)
	}
	return t
}
func testPlayer(t *testing.T, a *App, id string, p Prefs) *http.Cookie {
	t.Helper()
	storageExec(t, a.db, "INSERT INTO accounts(id,email,prefs,created) VALUES(?,?,?,?)", id, id+"@example.org", pack(p), now())
	raw := token()
	storageExec(t, a.db, "INSERT INTO sessions VALUES(?,?,?,?)", digest(raw), id, now()+1200, now())
	return &http.Cookie{Name: "gt_session", Value: raw}
}
func TestTaskGameCoverageAndBoundaries(t *testing.T) {
	a := testApp(t)
	b, err := readCycles(a.db)
	if err != nil || len(b) != 2*len(games) || len(games) < 8 {
		t.Fatal(err, len(b))
	}
	at := taskTime("2027-01-04 04:00")
	for _, g := range games {
		if _, known := taskSeeds[g.ID]; !known && g.ID != "fixture" {
			continue
		}
		for _, kind := range []string{"daily", "weekly"} {
			s := b[seriesKey(g.ID, kind)]
			stamp := at
			if g.ID == "planet" {
				stamp = stamp.Add(2 * time.Hour)
			}
			list := s.instances(stamp.Add(-time.Second), stamp.Add(time.Second), routineSettings{}, "")
			if len(list) != 2 || list[0].End != stamp.Unix() || list[1].Start != stamp.Unix() || list[1].ID == list[0].ID {
				t.Fatal(g.ID, kind, list)
			}
		}
	}
	unknown := starter(Game{ID: "future"})
	if len(unknown) != 2 || unknown[0].Source != "个人清单" || (routineSettings{}).reminder(unknown[0], "14:00", at, at.AddDate(0, 0, 1)) != 0 {
		t.Fatal("unsafe guesses")
	}
	weekly := b["ys/weekly"].instances(at, at.Add(time.Minute), routineSettings{Zone: "America/New_York", Weekly: "18:00"}, "")
	if len(weekly) != 1 || time.Unix(weekly[0].Remind, 0).In(cn).Format("2006-01-02 15:04") != "2027-01-04 07:00" {
		t.Fatal("weekly timezone", weekly)
	}
	for _, r := range []routineSettings{{Zone: "../etc"}, {Weekday: 7}, {Weekly: "24:00"}, {Daily: "-1:30"}} {
		if r.valid() {
			t.Fatal("unsafe setting", r)
		}
	}
	for k, v := range map[string]string{"daily": "0@09:00", "weekly": "8@10:00", "bad": "12:00"} {
		if validTasks(map[string]string{k: v}) {
			t.Fatal(k, v)
		}
	}
}

func TestTaskCompletionIsolationAndCalendar(t *testing.T) {
	a := testApp(t)
	p := Prefs{Games: map[string]Rule{"ys": {Tasks: map[string]string{"daily": ""}}}, CalendarAlarms: true, Routine: routineSettings{Daily: "20:00", Calendar: true}}
	if !p.valid() {
		t.Fatal("task-only rule rejected")
	}
	c := testPlayer(t, a, "first", p)
	testPlayer(t, a, "second", p)
	if call(a, "GET", "me/tasks", "", "").Code != 401 {
		t.Fatal("anonymous access")
	}
	if w := call(a, "GET", "me/tasks", "", "", c); w.Code != 200 || !strings.Contains(w.Body.String(), "ys-daily") {
		t.Fatal(w.Body.String())
	}
	b, _ := readCycles(a.db)
	at := taskTime("2027-01-03 19:59")
	tasks, _ := b.occurrences(a.db, "first", p, at, at.Add(time.Second))
	one := tasks[0]
	change := func(id string, v int, done bool, at time.Time) (occurrence, error) {
		tx, _ := a.db.Begin()
		defer tx.Rollback()
		result, err := completeTask(tx, id, nil, completionInput{one.ID, v, &done}, at)
		if err == nil {
			err = tx.Commit()
		}
		return result, err
	}
	if got, e := change("first", 0, true, at); e != nil || got.Version != 1 || !got.Done {
		t.Fatal(got, e)
	}
	if got, e := change("first", 0, true, at); e != nil || got.Version != 1 {
		t.Fatal("idempotence", e)
	}
	if _, e := change("first", 0, false, at); e == nil {
		t.Fatal("stale undo accepted")
	}
	if _, e := change("first", 1, false, time.Unix(one.End, 0)); e == nil {
		t.Fatal("late write accepted")
	}
	feed, err := a.taskCalendar("first", p, at)
	if err != nil {
		t.Fatal(err)
	}
	chunk := func(feed string) string {
		_, part, ok := strings.Cut(feed, "UID:task-"+one.ID+"@gentian")
		if !ok {
			t.Fatal("missing UID")
		}
		before, _, _ := strings.Cut(part, "END:VEVENT")
		return before
	}
	other, _ := a.taskCalendar("second", p, at)
	if strings.Contains(chunk(feed), "VALARM") || !strings.Contains(chunk(feed), "✓") || !strings.Contains(chunk(other), "VALARM") || strings.Contains(chunk(other), "✓") {
		t.Fatal("calendar isolation")
	}
	if _, e := change("first", 1, false, at); e != nil {
		t.Fatal(e)
	}
	feed, _ = a.taskCalendar("first", p, at)
	if !strings.Contains(chunk(feed), "VALARM") || !strings.Contains(chunk(feed), "SEQUENCE:2") {
		t.Fatal("lost undo")
	}
}
func TestTaskDispatchRechecksAndDeduplicates(t *testing.T) {
	a := testApp(t)
	p := Prefs{Games: map[string]Rule{"ys": {Tasks: map[string]string{"daily": "", "weekly": ""}}, "ak": {Tasks: map[string]string{"daily": ""}}}, Email: true, Routine: routineSettings{Daily: "20:00", Weekly: "20:00"}}
	testPlayer(t, a, "u", p)
	at := taskTime("2027-01-03 20:01")
	cfg := sampleSMTP()
	a.smtp.Store(&cfg)
	var bodies []string
	a.mail = func(ctx context.Context, c smtpConfig, to string, msg mailMessage) error {
		bodies = append(bodies, msg.Text)
		return nil
	}
	all, err := targets(a.db)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := readCycles(a.db)
	list, _ := b.occurrences(a.db, "u", p, at, at.Add(time.Second))
	if len(list) != 3 || len(a.taskBatches(b, all[0], at)) != 1 {
		t.Fatal(list)
	}
	all[0].prefs.Routine.Separate = true
	if len(a.taskBatches(b, all[0], at)) != 3 {
		t.Fatal("not split")
	}
	all[0].prefs.Routine.Separate = false
	for _, x := range list {
		if x.Game == "ak" {
			storageExec(t, a.db, "INSERT INTO task_progress VALUES('u',?,1,1,?,?)", x.ID, at.Unix(), x.End)
		}
	}
	for range 2 {
		a.dispatchTasks(context.Background(), all, at, deliverNow)
	}
	if len(bodies) != 1 || strings.Contains(bodies[0], "明日方舟") || !strings.Contains(bodies[0], "2 项") || !strings.Contains(bodies[0], "/subscriptions/tasks") {
		t.Fatal(bodies)
	}
	storageExec(t, a.db, "UPDATE accounts SET prefs='{}'")
	a.dispatchTasks(context.Background(), all, at.AddDate(0, 0, 1), deliverNow)
	if len(bodies) != 1 {
		t.Fatal("late unsubscribe")
	}
}
func TestCycleEvidenceAndExceptions(t *testing.T) {
	base := starter(findGame("ys"))[0]
	d := Document{ID: "ys-test", Game: "ys", Reference: "2027-01-01", Title: "维护调整"}
	check := func(text string, ok bool) cycleSpec {
		t.Helper()
		d.Text = text
		v, valid := cycleCandidate(d, cycleQuote{Quote: text})
		if valid != ok {
			t.Fatalf("%s accepted=%v", text, valid)
		}
		return v
	}
	check("限时活动期间，每日任务每日00:00刷新", false)
	check("国际服每日任务于每日04:00刷新", false)
	check("2027年1月5日日常任务刷新时间预计调整为05:00", false)
	check("每日任务延迟至09:00刷新", false)
	check("2027年1月5日服务器维护延迟至09:00结束", false)
	for _, qualifier := range []string{"限时活动期间，", "国际服", "预计"} {
		q := cycleQuote{Quote: "自2027年1月5日起，日常任务刷新时间调整为05:00"}
		d.Text = qualifier + q.Quote
		if _, ok := cycleCandidate(d, q); ok {
			t.Fatal("lost qualifier", qualifier)
		}
	}
	check("本周任务将在每周一04:00（服务器时间）刷新", false)
	one := check("2027年1月5日日常任务刷新延迟至09:00", true)
	at := taskTime("2027-01-05 05:00")
	list := cycleSeries{base, one}.instances(at, at.AddDate(0, 0, 1), routineSettings{}, "")
	if len(list) != 3 || list[0].End != taskTime("2027-01-05 09:00").Unix() || list[1].End != taskTime("2027-01-06 04:00").Unix() {
		t.Fatal(list)
	}
	skip := check("2027年1月5日日常任务暂停刷新", true)
	list = cycleSeries{base, skip}.instances(at, at.Add(time.Second), routineSettings{}, "")
	if len(list) != 1 || list[0].End-list[0].Start != 48*3600 {
		t.Fatal("skipped reset", list)
	}
	second := check("2027年1月5日日常任务刷新延迟至08:00", true)
	conflict := cycleSeries{base, one, second}.at(at.Unix())
	if !conflict.Conflict || conflict.Clock != "04:00" {
		t.Fatal(conflict)
	}
	d.Text = "限时探索「寻灯」于2027/01/03 04:00至2027/01/10 03:59，每2天04:00刷新。"
	extra, ok := cycleCandidate(d, cycleQuote{Title: "寻灯", Quote: "每2天04:00刷新", From: "2027/01/03 04:00", Until: "2027/01/10 03:59"})
	if !ok || extra.Days != 2 {
		t.Fatal("custom cycle", extra)
	}
	if found := cycleRules(d, ruleQuotes(d)); len(found) != 1 || found[0].ID != extra.ID || found[0].Doc != d.ID {
		t.Fatal("offline limited cycle", found)
	}
	list = cycleSeries{extra}.instances(taskTime("2027-01-01 01:00"), taskTime("2027-01-18 04:00"), routineSettings{}, "")
	if len(list) != 4 || list[3].End != extra.Until {
		t.Fatal("limited cycle end", list)
	}
	if _, ok = cycleCandidate(d, cycleQuote{Quote: "每日任务每日05:00刷新"}); ok {
		t.Fatal("fabricated OCR evidence")
	}
}
func TestNamedWeeklyActivityIsNotServerReset(t *testing.T) {
	d := Document{ID: "sr-n1520", Game: "sr", Title: "4.8版本「无名勋礼」更新", Reference: "2026-12-19", Text: "开启时间 4.8版本更新后 - 2027/02/01 03:59:00。本周任务将在每周一04:00（服务器时间）刷新。"}
	if got := cycleRules(d, ruleQuotes(d)); len(got) != 0 {
		t.Fatal(got)
	}
	d = Document{ID: "ys-n21892", Game: "ys", Title: "「砺行修远」：勤修馈赠", Reference: "2026-10-31", Text: "活动时间 2026/11/02 04:00 ~ 2027/01/25 03:59。完成每日砺行目标。当周达成5次每日砺行目标，即可达成本周砺行目标。累计达成8次每周砺行目标后解锁奖励。每周砺行目标可兑换阶段奖励。砺行复礼每周重置。"}
	goals := windowGoals(d)
	if len(goals) != 2 || goals[0].Title != "每日砺行目标" || goals[1].Title != "每周砺行目标" || goals[1].Days != 7 || goals[1].ID == "weekly" || goals[0].Until != taskTime("2027-01-25 03:59").Unix() {
		t.Fatal(goals)
	}
	for _, bad := range []string{"03:59:01至2027/01/27 12:00 ~ 2027/01/31 23:00", "03:58", "19:00", "03:59，每周一05:00刷新", "03:59（国际服）"} {
		b := d
		b.Text = strings.Replace(b.Text, "03:59", bad, 1)
		if got := windowGoals(b); len(got) > 0 {
			t.Fatal(bad, got)
		}
	}
}

type cycleTransport func(*http.Request) (*http.Response, error)

func (f cycleTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCycleOutputLimitRetry(t *testing.T) {
	a := testApp(t)
	c := defaults()
	c.key = "fixture"
	d := Document{ID: "ys-n1", Game: "ys", Reference: "2027-01-01", Text: "每日任务每日04:00刷新"}
	var calls []int
	a.client = &http.Client{Transport: cycleTransport(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Max int `json:"max_output_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, body.Max)
		response := `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}`
		if len(calls) == 2 {
			text := pack(map[string]any{"rules": []cycleQuote{{Quote: d.Text}}})
			response = pack(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": text}}}}})
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	rules, method, after := a.scanCycles(context.Background(), c, d, false)
	if len(calls) != 2 || calls[1] <= calls[0] || len(rules) != 1 || after != 0 || !strings.Contains(method, "原文校验") {
		t.Fatal(calls, method, rules)
	}
	c.Daily = 3
	rules, method, after = a.scanCycles(context.Background(), c, d, false)
	if len(calls) != 3 || len(rules) != 1 || after <= now() || !strings.Contains(method, "次日额度") {
		t.Fatal(calls, method, rules)
	}
}
func TestAutomaticCycleRescan(t *testing.T) {
	a := testApp(t)
	d := Document{ID: "ys-n31", Game: "ys", Reference: "2027-01-01", Title: "更新说明", Text: "自2027年1月5日起，日常任务刷新时间调整为05:00。"}
	calls := 0
	a.client = &http.Client{Transport: cycleTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		text := pack(map[string]any{"rules": []cycleQuote{{Quote: d.Text}}})
		answer := pack(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": text}}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer))}, nil
	})}
	storageExec(t, a.db, "INSERT INTO config VALUES(1,?,?,1)", pack(defaults()), a.seal("fixture"))
	for i, clock := range []string{"05:00", "06:00"} {
		d.Text = strings.Replace(d.Text, "05:00", clock, 1)
		if err := a.ingest(findGame("ys"), []Document{d}); err != nil {
			t.Fatal(err)
		}
		storageExec(t, a.db, "UPDATE docs SET state='ai'")
		b, _ := readCycles(a.db)
		if len(b["ys/daily"]) != 1 {
			t.Fatal("old hash stayed live")
		}
		worked, err := a.scanNext(context.Background())
		if !worked || err != nil {
			t.Fatal(worked, err)
		}
		b, _ = readCycles(a.db)
		if spec := b["ys/daily"].at(taskTime("2027-01-06 09:00").Unix()); spec.Clock != clock || calls != i+1 {
			t.Fatal(spec, calls)
		}
		if worked, _ = a.scanNext(context.Background()); worked {
			t.Fatal("unchanged scan repeated")
		}
	}
	var info map[string]any
	if json.Unmarshal(call(a, "GET", "admin/docs/"+d.ID, "", a.admin).Body.Bytes(), &info) != nil || info["cycles"] == nil {
		t.Fatal("admin trace")
	}
}

func TestNewGameDiscoversRoutinesAndNamedTasks(t *testing.T) {
	// Register only the normal game adapter metadata. No seed or UI changes.
	old := games
	defer func() { games = old }()
	g := Game{ID: "future", Name: "新游戏", Region: "国服"}
	games = append(games, g)
	a := testApp(t)
	d := Document{ID: "future-n1", Game: g.ID, Reference: "2027-01-01", Text: "日常任务每日凌晨5点刷新。周常任务每周三05:30重置。常驻玩法「远航」每周五07:00刷新。"}
	if err := a.ingest(g, []Document{d}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.process(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ok, err := a.scanNext(context.Background()); !ok || err != nil {
		t.Fatal(err)
	}
	b, _ := readCycles(a.db)
	at := taskTime("2027-01-10 12:00")
	daily := b["future/daily"].at(at.Unix())
	weekly := b["future/weekly"].at(at.Unix())
	if daily.Clock != "05:00" || weekly.Clock != "05:30" || weekly.Weekday != 3 || daily.Source == "个人清单" {
		t.Fatal(daily, weekly)
	}
	d.Text = "2027年1月13日周常任务刷新延迟至09:00。"
	updates := cycleRules(d, ruleQuotes(d))
	w := append(b["future/weekly"], updates...)
	if len(updates) != 1 || w.at(taskTime("2027-01-13 07:00").Unix()).Clock != "09:00" || w.at(taskTime("2027-01-20 07:00").Unix()).Clock != "05:30" {
		t.Fatal("automatic one-day delay", w)
	}
	key := "extra-" + digest("远航")[:16]
	if len(b["future/"+key]) != 1 || b["future/"+key][0].Weekday != 5 {
		t.Fatal(b["future/"+key])
	}
	list := b["future/"+key].instances(at, at.Add(time.Second), routineSettings{}, "4@21:30")
	if len(list) != 1 || list[0].Remind != taskTime("2027-01-14 21:30").Unix() {
		t.Fatal(list)
	}
}
func TestCyclePosterMustAgree(t *testing.T) {
	a := testApp(t)
	d := Document{ID: "ys-poster", Game: "ys", Reference: "2027-01-01", Title: "日常任务调整", Images: []string{"https://web.hycdn.cn/announce/images/notice.png"}}
	a.media = &http.Client{Transport: cycleTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n"))}, nil
	})}
	c := defaults()
	c.key = "fixture"
	calls := 0
	a.client = &http.Client{Transport: cycleTransport(func(req *http.Request) (*http.Response, error) {
		input, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(input), "input_image") || strings.Contains(string(input), "05:00") {
			t.Fatal("image missing or second read prompted with answer")
		}
		calls++
		rules := []cycleQuote{{Quote: "自2027年1月5日起，日常任务刷新时间调整为05:00。"}}
		if calls == 2 {
			rules[0].Quote = strings.ReplaceAll(rules[0].Quote, "05:00", "06:00")
		}
		text := pack(map[string]any{"rules": rules})
		answer := pack(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": text}}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer))}, nil
	})}
	got, _, _ := a.scanCycles(context.Background(), c, d, true)
	if len(got) != 0 || calls != 2 {
		t.Fatal("conflicting reads", got, calls)
	}
	got, _, _ = a.scanCycles(context.Background(), c, d, true)
	if len(got) != 1 || calls != 4 || got[0].Clock != "05:00" {
		t.Fatal("matching reads", got, calls)
	}
}
func TestLimitedCyclePartialDaysAndConflictingEvidence(t *testing.T) {
	from := taskTime("2027-01-01 10:00")
	until := taskTime("2027-01-03 19:00")
	extra := cycleSpec{ID: "extra-0000000000000000", Game: "ak", Days: 1, Clock: "04:00", From: from.Unix(), Until: until.Unix()}
	records := cycleSeries{extra}.instances(from.AddDate(0, 0, -1), until.AddDate(0, 0, 1), routineSettings{Daily: "20:00"}, "")
	if len(records) != 3 || records[0].Start != from.Unix() || records[2].End != until.Unix() || records[2].Remind != 0 {
		t.Fatal(records)
	}
	if live := (cycleSeries{extra}).instances(until, until.Add(time.Second), routineSettings{}, ""); len(live) != 0 {
		t.Fatal(live)
	}
	d := Document{ID: "ys-n10", Game: "ys", Reference: "2027-01-01", Text: "「探险」2027/01/01 10:00 至 2027/01/03 19:00。" + strings.Repeat("其他活动", 400) + "任务每日04:00刷新"}
	if _, ok := cycleCandidate(d, cycleQuote{Title: "探险", Quote: "任务每日04:00刷新", From: "2027/01/01 10:00", Until: "2027/01/03 19:00"}); ok {
		t.Fatal("joined unrelated sections")
	}
}
