package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // The runtime image has no zoneinfo directory.
)

// The current catalog serves the mainland servers. Account time zones affect
// reminder clocks only, never the boundary of a game day.
const serverZone = "Asia/Shanghai"

type routineSettings struct {
	Zone     string `json:"zone,omitempty"`
	Daily    string `json:"daily,omitempty"`
	Weekly   string `json:"weekly,omitempty"`
	Weekday  int    `json:"weekday,omitempty"`
	Separate bool   `json:"separate,omitempty"`
	Calendar bool   `json:"calendar,omitempty"`
}

var (
	clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	taskKey      = regexp.MustCompile(`^(daily|weekly|extra-[0-9a-f]{16})$`)
	zonePattern  = regexp.MustCompile(`^[A-Za-z0-9_+/-]{1,64}$`)
)

func (s routineSettings) location() *time.Location {
	if s.Zone == "" || s.Zone == serverZone {
		return cn
	}
	if !zonePattern.MatchString(s.Zone) || s.Zone == "Local" {
		return nil
	}
	loc, _ := time.LoadLocation(s.Zone)
	return loc
}
func (s routineSettings) valid() bool {
	return s.Weekday >= 0 && s.Weekday < 7 && s.location() != nil && (s.Daily == "" || clockPattern.MatchString(s.Daily)) && (s.Weekly == "" || clockPattern.MatchString(s.Weekly))
}
func validTasks(m map[string]string) bool {
	if len(m) > 40 {
		return false
	}
	for key, v := range m {
		if !taskKey.MatchString(key) {
			return false
		}
		if v == "" || v == "-" {
			continue
		}
		if day, clock, ok := strings.Cut(v, "@"); ok {
			if key == "daily" || len(day) != 1 || day[0] < '0' || day[0] > '6' {
				return false
			}
			v = clock
		}
		if !clockPattern.MatchString(v) {
			return false
		}
	}
	return true
}

type cycleSpec struct {
	ID       string `json:"id"`
	Game     string `json:"game"`
	Title    string `json:"title"`
	Days     int    `json:"days"`
	Clock    string `json:"clock"`
	Weekday  int    `json:"weekday"`
	Source   string `json:"source"`
	Doc      string `json:"doc,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	URL      string `json:"url,omitempty"`
	From     int64  `json:"from,omitempty"`
	Until    int64  `json:"until,omitempty"`
	Skip     bool   `json:"skip,omitempty"`
	Conflict bool   `json:"conflict,omitempty"`
}

type taskSeed struct{ daily, weekly, clock, ref string }

var taskSeeds = map[string]taskSeed{
	"ys":       {"每日委托", "每周征讨", "04:00", "https://www.hoyolab.com/article/22996907"},
	"sr":       {"每日实训", "模拟宇宙 · 每周积分", "04:00", "https://esports.gg/news/honkai-star-rail/what-time-does-the-honkai-star-rail-daily-reset-happen/"},
	"zzz":      {"每日活跃", "丽都周纪", "04:00", "https://senseos.gg/guides/zenless-zone-zero/zenless-zone-zero-daily-and-weekly-resets/"},
	"planet":   {"每日星球事务", "每周补签检查", "06:00", "https://askpetitplanet.com/zh-hans/wiki/daily-reset"},
	"ww":       {"每日活跃", "每周战歌重奏", "04:00", "https://wutheringwaves.wiki.gg/wiki/Daily_Reset"},
	"roco":     {"每日材料采集", "每周赛季作业", "04:00", "https://news.17173.com/content/04122026/124104654.shtml"},
	"ak":       {"日常任务", "周常任务", "04:00", "https://wiki.biligame.com/arknights/任务"},
	"endfield": {"每日活跃", "危境再现", "04:00", "https://endfield.wiki.gg/"},
}

func starter(g Game) []cycleSpec {
	s, ok := taskSeeds[g.ID]
	source := "国服基础规则"
	if !ok {
		s = taskSeed{"每日清单", "每周清单", "00:00", ""}
		source = "个人清单"
	}
	dailyURL, weeklyURL := s.ref, s.ref
	switch g.ID {
	case "roco":
		dailyURL = "https://gl.ali213.net/html/2026-4/1761179.html"
	case "planet":
		weeklyURL = "https://mumu-petitplanet.com/zh-cn/footprints/"
	case "ys":
		dailyURL = "https://wiki.biligame.com/ys/委托"
		weeklyURL = "https://game8.jp/genshin/667771"
	case "ww":
		weeklyURL = "https://nod.wiki/zh-cn/wuthering-waves/wiki/dungeons/20010008"
	case "zzz":
		weeklyURL = "https://www.taptap.cn/moment/618185972844069885"
	}
	return []cycleSpec{
		{Game: g.ID, ID: "daily", Title: s.daily, Days: 1, Clock: s.clock, Source: source, URL: dailyURL},
		{Game: g.ID, ID: "weekly", Title: s.weekly, Days: 7, Weekday: 1, Clock: s.clock, Source: source, URL: weeklyURL},
	}
}

// Each series has a stable subscription key even when a version changes its
// reset time. An explicit one-day exception expires without any writes.
type cycleSeries []cycleSpec
type cycleBook map[string]cycleSeries

func seriesKey(g, id string) string { return g + "/" + id }

const cycleRulesSQL = `SELECT s.rules FROM cycle_scans s JOIN docs d ON d.id=s.doc AND s.hash=d.hash
 WHERE s.rules NOT IN ('[]','null') ORDER BY s.doc`

func readCycles(q queryer) (cycleBook, error) {
	book := cycleBook{}
	add := func(c cycleSpec) { k := seriesKey(c.Game, c.ID); book[k] = append(book[k], c) }
	for _, g := range games {
		for _, c := range starter(g) {
			add(c)
		}
	}
	rows, err := q.Query(cycleRulesSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var candidates []cycleSpec
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &candidates); err != nil {
			return nil, err
		}
		for _, c := range candidates {
			if findGame(c.Game).ID != "" {
				add(c)
			}
		}
	}
	return book, rows.Err()
}
func (s cycleSeries) at(ts int64) cycleSpec {
	var best cycleSpec
	for _, c := range s {
		if c.From > ts || c.Until > 0 && ts >= c.Until || c.From < best.From {
			continue
		}
		if best.ID != "" && c.From == best.From {
			if c.Clock != best.Clock || c.Weekday != best.Weekday || c.Days != best.Days || c.Skip != best.Skip || c.Until != best.Until {
				best.Conflict = true
			}
			continue
		}
		best = c
	}
	if best.Conflict {
		// Revert to the last non-conflicting rule. Never invent a new clock.
		old := s.at(best.From - 1)
		if old.Until > 0 && old.Until <= ts {
			return cycleSpec{}
		}
		old.Conflict = true
		return old
	}
	if best.Until > 0 && (best.ID == "daily" || best.ID == "weekly") {
		// An exception needs an established reset on this day. In particular,
		// a future game's weekly reset need not fall on a Monday.
		prev := s.at(best.From - 1)
		if prev.ID == "" || prev.Conflict || prev.Source == "个人清单" || prev.Days == 7 && int(time.Unix(best.From, 0).In(cn).Weekday()) != prev.Weekday {
			return prev
		}
		best.Weekday = prev.Weekday
		if best.Skip {
			best.Clock = prev.Clock
		}
	}
	return best
}
func (b cycleBook) catalog(at time.Time) []cycleSpec {
	list := []cycleSpec{}
	for _, s := range b {
		c := s.at(at.Unix())
		if c.ID == "" {
			for _, v := range s {
				if v.From > at.Unix() && (c.ID == "" || v.From < c.From) {
					c = s.at(v.From)
				}
			}
		}
		if c.ID != "" {
			list = append(list, c)
		}
	}
	slices.SortFunc(list, func(a, b cycleSpec) int { return strings.Compare(a.Game+a.ID, b.Game+b.ID) })
	return list
}
func (a *App) availableTasks(uid string, p Prefs) bool {
	var catalog []cycleSpec
	var old Prefs
	for game, r := range p.Games {
		for id, v := range r.Tasks {
			if id == "daily" || id == "weekly" {
				continue
			}
			if catalog == nil {
				var raw string
				book, err := readCycles(a.db)
				catalog = book.catalog(time.Now())
				if err != nil || a.db.QueryRow("SELECT prefs FROM accounts WHERE id=?", uid).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &old) != nil {
					return false
				}
			}
			if before, ok := old.Games[game].Tasks[id]; ok && v == before {
				continue
			}
			if !slices.ContainsFunc(catalog, func(c cycleSpec) bool {
				return c.Game == game && c.ID == id && !c.Conflict && (c.Days == 7 || !strings.Contains(v, "@"))
			}) {
				return false
			}
		}
	}
	return true
}

type occurrence struct {
	ID      string `json:"id"`
	Game    string `json:"game"`
	Task    string `json:"task"`
	Title   string `json:"title"`
	Start   int64  `json:"start"`
	End     int64  `json:"end"`
	Remind  int64  `json:"remind,omitempty"`
	Done    bool   `json:"done"`
	Version int    `json:"version"`
	Updated int64  `json:"-"`
}

func dayIn(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}
func onDay(day time.Time, clock string) time.Time {
	t, _ := time.Parse("15:04", clock)
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location())
}
func (s routineSettings) reminder(c cycleSpec, custom string, from, to time.Time) int64 {
	if custom == "-" || c.Source == "个人清单" || c.Conflict {
		return 0
	}
	loc := s.location()
	if loc == nil {
		return 0
	}
	clock, weekday := s.Daily, s.Weekday
	if c.Days == 7 {
		clock = s.Weekly
	}
	if custom != "" {
		clock = custom
		if d, t, ok := strings.Cut(custom, "@"); ok {
			weekday = int(d[0] - '0')
			clock = t
		}
	}
	if clock == "" {
		return 0
	}
	// For multi-day cycles pick the final eligible local clock, excluding
	// the next reset. A missing wall clock (spring DST gap) is skipped.
	for d := dayIn(to, loc); !d.Before(dayIn(from, loc)); d = d.AddDate(0, 0, -1) {
		if c.Days == 7 && int(d.Weekday()) != weekday {
			continue
		}
		t := onDay(d, clock)
		if t.Format("15:04") == clock && !t.Before(from) && t.Before(to) {
			return t.Unix()
		}
	}
	return 0
}

func (series cycleSeries) instances(from, to time.Time, s routineSettings, custom string) []occurrence {
	var active cycleSpec
	var start time.Time
	var out []occurrence
	closeAt := func(end time.Time) {
		if active.ID == "" {
			return
		}
		if active.Until > 0 && active.Until < end.Unix() && strings.HasPrefix(active.ID, "extra-") {
			end = time.Unix(active.Until, 0)
		}
		if start.Before(to) && end.After(from) && start.Before(end) {
			id := fmt.Sprintf("%s-%s-%d", active.Game, active.ID, start.Unix())
			out = append(out, occurrence{ID: id, Game: active.Game, Task: active.ID, Title: active.Title, Start: start.Unix(), End: end.Unix(), Remind: s.reminder(active, custom, start, end)})
		}
	}
	// Scan calendar days instead of adding 24 hours to the previous boundary.
	// This keeps adjacent instances contiguous across a moved or skipped reset.
	span := 1
	for _, c := range series {
		span = max(span, c.Days)
	}
	last := dayIn(to, cn).AddDate(0, 0, span*2+1)
	for d := dayIn(from, cn).AddDate(0, 0, -span*2-1); !d.After(last); d = d.AddDate(0, 0, 1) {
		c := series.at(d.Unix())
		// The first period starts at the exact opening, even when the
		// announcement opens after the daily reset. Evaluate the last day at
		// midnight so a closing time earlier than 23:59 does not erase it.
		if c.ID == "" {
			c = series.at(d.AddDate(0, 0, 1).Unix() - 1)
		}
		if c.ID == "" {
			for _, v := range series {
				if v.From >= d.Unix() && v.From < d.AddDate(0, 0, 1).Unix() {
					c = series.at(v.From)
					break
				}
			}
		}
		if c.ID == "" || c.Skip {
			continue
		}
		if strings.HasPrefix(c.ID, "extra-") && c.Until > 0 && c.From >= d.Unix() && c.From < d.AddDate(0, 0, 1).Unix() {
			t := time.Unix(c.From, 0)
			closeAt(t)
			if !t.Before(to) {
				return out
			}
			active = c
			start = t
		}
		if c.Days == 7 && int(d.Weekday()) != c.Weekday {
			continue
		}
		if c.Days != 1 && c.Days != 7 && int(d.Sub(dayIn(time.Unix(c.From, 0), cn)).Hours()/24)%c.Days != 0 {
			continue
		}
		t := onDay(d, c.Clock)
		if t.Equal(start) || t.Unix() < c.From || c.Until > 0 && t.Unix() >= c.Until {
			continue
		}
		closeAt(t)
		if !t.Before(to) {
			return out
		}
		active = c
		start = t
	}
	if active.Until > 0 && strings.HasPrefix(active.ID, "extra-") {
		closeAt(time.Unix(active.Until, 0))
	}
	return out
}
func (book cycleBook) instances(p Prefs, from, to time.Time) []occurrence {
	list := []occurrence{}
	for g, r := range p.Games {
		for id, v := range r.Tasks {
			if series := book[seriesKey(g, id)]; len(series) > 0 {
				list = append(list, series.instances(from, to, p.Routine, v)...)
			}
		}
	}
	return list
}

func (book cycleBook) occurrences(q queryer, uid string, p Prefs, from, to time.Time) ([]occurrence, error) {
	return withProgress(q, uid, book.instances(p, from, to))
}

// Probe the existing (uid, instance) key in one query. A postponed reset
// can move the saved end outside the window without changing the instance.
const taskProgressSQL = `SELECT instance,done,version,updated FROM task_progress
 WHERE uid=? AND instance IN (SELECT value FROM json_each(?))`

func withProgress(q queryer, uid string, list []occurrence) ([]occurrence, error) {
	if len(list) == 0 {
		return list, nil
	}
	ids := make([]string, len(list))
	index := make(map[string]*occurrence, len(list))
	for i := range list {
		ids[i] = list[i].ID
		index[list[i].ID] = &list[i]
	}
	rows, err := q.Query(taskProgressSQL, uid, pack(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var done bool
		var v int
		var updated int64
		if err = rows.Scan(&id, &done, &v, &updated); err != nil {
			return nil, err
		}
		if t := index[id]; t != nil {
			t.Done = done
			t.Version = v
			t.Updated = updated
		}
	}
	slices.SortFunc(list, func(a, b occurrence) int {
		if a.End != b.End {
			return int(a.End - b.End)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return list, rows.Err()
}

type prefReader interface{ QueryRow(string, ...any) *sql.Row }

func accountPrefs(q prefReader, uid string) (Prefs, int, error) {
	var p Prefs
	var raw string
	var rev int
	err := q.QueryRow("SELECT prefs,rev FROM accounts WHERE id=?", uid).Scan(&raw, &rev)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &p)
	}
	return p, rev, err
}

type completionInput struct {
	Instance string `json:"instance"`
	Version  int    `json:"version"`
	Done     *bool  `json:"done"`
}

var errStaleTask = errors.New("本期任务或状态已更新，请刷新后再试")

func completeTask(tx *sql.Tx, uid string, allowed []string, in completionInput, at time.Time) (occurrence, error) {
	var empty occurrence
	if in.Done == nil || in.Version < 0 || len(in.Instance) > 120 {
		return empty, errStaleTask
	}
	p, _, err := accountPrefs(tx, uid)
	if err != nil {
		return empty, err
	}
	b, err := readCycles(tx)
	if err != nil {
		return empty, err
	}
	list, err := b.occurrences(tx, uid, p, at, at.Add(time.Second))
	if err != nil {
		return empty, err
	}
	for _, t := range list {
		if t.ID != in.Instance || allowed != nil && !slices.Contains(allowed, t.Game) {
			continue
		}
		if t.Done == *in.Done {
			return t, nil
		}
		if t.Version != in.Version {
			return empty, errStaleTask
		}
		t.Version++
		t.Done = *in.Done
		t.Updated = at.Unix()
		_, err = tx.Exec(`INSERT INTO task_progress(uid,instance,done,version,updated,ends) VALUES(?,?,?,?,?,?)
 ON CONFLICT(uid,instance) DO UPDATE SET done=excluded.done,version=excluded.version,updated=excluded.updated,ends=excluded.ends`, uid, t.ID, t.Done, t.Version, t.Updated, t.End)
		return t, err
	}
	return empty, errStaleTask
}
func (a *App) taskRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		b, err := readCycles(a.db)
		if !internal(w, err) {
			respond(w, b.catalog(time.Now()))
		}
	})
	m.HandleFunc("GET /api/v1/me/tasks", func(w http.ResponseWriter, r *http.Request) {
		uid := a.require(w, r)
		if uid == "" {
			return
		}
		p, rev, err := accountPrefs(a.db, uid)
		if internal(w, err) {
			return
		}
		b, err := readCycles(a.db)
		if internal(w, err) {
			return
		}
		at := time.Now().Truncate(time.Second)
		end := at.Add(time.Second)
		if r.URL.Query().Get("range") == "week" {
			end = at.AddDate(0, 0, 7)
		}
		list, err := b.occurrences(a.db, uid, p, at, end)
		if !internal(w, err) {
			respond(w, map[string]any{"at": at.Unix(), "revision": rev, "items": list})
		}
	})
	m.HandleFunc("PUT /api/v1/me/tasks", func(w http.ResponseWriter, r *http.Request) {
		uid := a.require(w, r)
		if uid == "" {
			return
		}
		var in completionInput
		if !read(w, r, &in) {
			return
		}
		tx, err := a.db.Begin()
		if internal(w, err) {
			return
		}
		defer tx.Rollback()
		t, err := completeTask(tx, uid, nil, in, time.Now().Truncate(time.Second))
		if errors.Is(err, errStaleTask) {
			fail(w, 409, err.Error())
			return
		}
		if !internal(w, err) && !internal(w, tx.Commit()) {
			respond(w, t)
		}
	})
}
