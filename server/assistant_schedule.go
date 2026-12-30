package main

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

type scheduleInput struct {
	Game     string `json:"game,omitempty"`
	From     string `json:"from,omitempty" jsonschema:"Inclusive local YYYY-MM-DD"`
	Until    string `json:"until,omitempty" jsonschema:"Exclusive local YYYY-MM-DD"`
	Kind     string `json:"kind,omitempty" jsonschema:"event, banner, version, live, code"`
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA time zone. Defaults to the briefing zone"`
	Ending   bool   `json:"ending,omitempty" jsonschema:"Only entries with deadlines in the requested period, including completed items"`
}

func (s *assistantSession) zone(raw string) *time.Location {
	if raw == "" {
		raw = s.briefingPrefs.Settings.Timezone
	}
	if raw == serverZone || raw == "" {
		return time.FixedZone(serverZone, 8*3600)
	}
	return (routineSettings{Zone: raw}).location()
}
func (s *assistantSession) window(from, until string, days int, loc *time.Location) (time.Time, time.Time, error) {
	if loc == nil {
		return time.Time{}, time.Time{}, errQuery
	}
	start := s.at.In(loc)
	var err error
	if from != "" {
		start, err = time.ParseInLocation(time.DateOnly, from, loc)
		if err != nil {
			return start, start, errQuery
		}
	}
	end := start.AddDate(0, 0, days)
	if until != "" {
		end, err = time.ParseInLocation(time.DateOnly, until, loc)
	}
	if err != nil || !end.After(start) || end.After(start.AddDate(0, 0, 31)) || start.Before(s.at.AddDate(0, -3, 0)) || start.After(s.at.AddDate(1, 0, 0)) {
		return start, end, errQuery
	}
	return start, end, nil
}
func timeEdge(raw string, end bool) time.Time {
	if len(raw) == 10 {
		t, err := time.ParseInLocation(time.DateOnly, raw, cn)
		if err != nil {
			return time.Time{}
		}
		if end {
			return t.AddDate(0, 0, 1)
		}
		return t
	}
	t, _ := time.Parse(time.RFC3339, raw)
	return t
}
func localStamp(raw string, loc *time.Location) string {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.In(loc).Format(time.RFC3339)
	}
	return raw
}
func displayStamp(st changeStamp, loc *time.Location) changeStamp {
	st.Start, st.End = localStamp(st.Start, loc), localStamp(st.End, loc)
	return st.forDisplay()
}

// Date-only notices are calendar labels, not UTC instants.
func scheduleEdge(raw string, loc *time.Location) time.Time {
	if len(raw) == 10 {
		t, _ := time.ParseInLocation(time.DateOnly, raw, loc)
		return t
	}
	return timeEdge(raw, false)
}
func inWindow(raw string, from, to time.Time) bool {
	if raw == "" {
		return false
	}
	if len(raw) == 10 {
		return raw >= from.Format(time.DateOnly) && raw <= to.Add(-time.Nanosecond).Format(time.DateOnly)
	}
	t := scheduleEdge(raw, from.Location())
	return !t.Before(from) && t.Before(to)
}

type scheduleEntry struct {
	Event      changeStamp `json:"event"`
	Edge       string      `json:"edge,omitempty"`
	Sequence   int         `json:"sequence"`
	Precision  string      `json:"precision"`
	URL        string      `json:"url"`
	Drop       string      `json:"drop,omitempty"`
	Done       bool        `json:"done"`
	Subscribed bool        `json:"subscribed"`
	Actionable bool        `json:"actionable"`
}
type noticeExcerpt struct {
	ID    string `json:"id"`
	Game  string `json:"game"`
	Title string `json:"title"`
	Label string `json:"label"`
	Text  string `json:"text"`
	URL   string `json:"url"`
}

var (
	skipExcerpt      = regexp.MustCompile(`https?:|兑换码|版本维护前|[0-9]{1,2}[:：][0-9]{2}`)
	conditionExcerpt = regexp.MustCompile(`等级|等阶|前置|解锁|条件|主线`)
	rewardExcerpt    = regexp.MustCompile(`领取|获得|奖励|兑换`)
	playExcerpt      = regexp.MustCompile(`挑战|玩法|参与|完成|投稿`)
)

func excerpt(ev Event, url string) (noticeExcerpt, bool) {
	text := strings.TrimSpace(ev.Brief)
	if text == "" && ev.Method == "ai" {
		text = strings.TrimSpace(ev.Summary)
	}
	var label string
	switch {
	case ev.Kind != "event" || ev.Tentative || ev.Cancelled || len([]rune(text)) < 10 || len([]rune(text)) > 124 || skipExcerpt.MatchString(text):
		return noticeExcerpt{}, false
	case conditionExcerpt.MatchString(text):
		label = "参与条件"
	case rewardExcerpt.MatchString(text):
		label = "奖励领取"
	case playExcerpt.MatchString(text):
		label = "玩法说明"
	default:
		return noticeExcerpt{}, false
	}
	return noticeExcerpt{ev.ID, ev.Game, scheduleTitle(ev.Kind, ev.Title), label, text, url}, true
}

type agendaView struct {
	list    []scheduleEntry
	briefs  []noticeExcerpt
	limited bool
}

func (s *assistantSession) agenda(in scheduleInput, from, to time.Time, drops []codeDrop, personal bool, sections []string) (agendaView, error) {
	v := agendaView{list: []scheduleEntry{}, briefs: []noticeExcerpt{}}
	if in.Game != "" && !s.allowed(in.Game) || in.Kind != "" && in.Kind != "code" && !validKind(in.Kind) {
		return v, errQuery
	}
	if sections != nil && !slices.Contains(sections, "deadlines") && !slices.Contains(sections, "starts") && !slices.Contains(sections, "briefs") {
		return v, nil
	}
	events, err := reviewedSchedules(s.tx)
	if err != nil {
		return v, err
	}
	loc := from.Location()
	var articles []Event
	for _, ev := range projectDrops(events, drops) {
		if !s.allowed(ev.Game) || in.Game != "" && in.Game != ev.Game || in.Kind != "" && in.Kind != ev.Kind {
			continue
		}
		if personal && (!followsChange(s.prefs, ev) || ev.Cancelled || ev.Kind == "code") {
			continue
		}
		first, last := ev.Start, ev.End
		if first == "" {
			first = last
		}
		if last == "" {
			last = first
		}
		if first == "" || !scheduleEdge(first, loc).Before(to) || scheduleEdge(last, loc).Before(dayIn(from, loc)) || len(last) > 10 && scheduleEdge(last, loc).Before(from) {
			continue
		}
		ends := inWindow(ev.End, from, to)
		if in.Ending && !ends {
			continue
		}
		if sections == nil || slices.Contains(sections, "briefs") {
			articles = append(articles, ev)
		}
		edge := ""
		starts := inWindow(ev.Start, from, to)
		switch {
		case ends && (sections == nil || slices.Contains(sections, "deadlines")):
			edge = "end"
		case starts && (sections == nil || slices.Contains(sections, "starts")):
			edge = "start"
		case sections != nil:
			continue
		}
		if len(v.list) >= 100 {
			v.limited = true
			continue
		}
		precision := "时刻"
		if len(first) == 10 || len(last) == 10 {
			precision = "含仅日期"
		}
		if ev.Start == "" {
			precision += " · 未注明开始时间"
		}
		if ev.End == "" {
			precision += " · 未注明结束时间"
		}
		_, sub := s.prefs.match(ev)
		if ev.Kind == "code" {
			sub = s.prefs.categoryPrefs(ev.Game, ev.Drop, ev.CodeCategory).any()
		}
		v.list = append(v.list, scheduleEntry{Edge: edge, Event: displayStamp(stamp(ev), loc), Sequence: ev.Sequence, Precision: precision, URL: s.origin + "/?event=" + ev.ID, Drop: ev.Drop, Done: s.prefs.completed(ev), Subscribed: sub, Actionable: sub && actionableEvent(ev, s.at)})
	}
	slices.SortStableFunc(articles, func(a, b Event) int {
		if (a.Brief == "") != (b.Brief == "") {
			if a.Brief != "" {
				return -1
			}
			return 1
		}
		return int(b.Updated - a.Updated)
	})
	seen := map[string]bool{}
	for _, ev := range articles {
		if ev.End != "" && !timeEdge(ev.End, true).After(s.at) || ev.End == "" && timeEdge(ev.Start, true).Before(dayIn(s.at, loc)) {
			continue
		}
		key := ev.Doc
		if key == "" {
			key = ev.ID
		}
		if note, ok := excerpt(ev, s.origin+"/?event="+ev.ID); ok && !seen[key] {
			seen[key] = true
			v.briefs = append(v.briefs, note)
			if len(v.briefs) >= 12 {
				break
			}
		}
	}
	return v, nil
}

type focusGroup struct {
	Game   string   `json:"game"`
	Edge   string   `json:"edge"`
	At     string   `json:"at"`
	IDs    []string `json:"ids"`
	Titles []string `json:"titles"`
}

func groupFocus(entries []scheduleEntry, day string, at time.Time, sections []string) []focusGroup {
	out := []focusGroup{}
	groups := map[string]int{}
	for _, v := range entries {
		ev := v.Event
		if ev.Tentative || ev.Cancelled || ev.Kind == "code" || v.Done {
			continue
		}
		edge, when := "end", ev.End
		if v.Edge == "start" || !strings.HasPrefix(when, day) {
			if sections != nil && !slices.Contains(sections, "starts") {
				continue
			}
			edge, when = "start", ev.Start
		}
		if !strings.HasPrefix(when, day) || len(ev.End) > 10 && !timeEdge(ev.End, true).After(at) {
			continue
		}
		key := ev.ID
		if edge == "end" && len(when) > 10 {
			key = ev.Game + ":" + when
		}
		i, ok := groups[key]
		if !ok {
			i = len(out)
			groups[key] = i
			out = append(out, focusGroup{Game: ev.Game, Edge: edge, At: when})
		}
		out[i].IDs = append(out[i].IDs, ev.ID)
		out[i].Titles = append(out[i].Titles, ev.Title)
	}
	slices.SortStableFunc(out, func(a, b focusGroup) int {
		if a.Edge != b.Edge {
			return strings.Compare(a.Edge, b.Edge)
		}
		return strings.Compare(a.At, b.At)
	})
	return out
}
func (s *assistantSession) schedule(in scheduleInput) (toolResult, error) {
	from, to, err := s.window(in.From, in.Until, 7, s.zone(in.Timezone))
	if err != nil {
		return nil, err
	}
	drops, err := recentDrops(s.tx, s.at.Unix())
	if err != nil {
		return nil, err
	}
	v, err := s.agenda(in, from, to, drops, false, nil)
	return toolResult{"generated": s.at.In(from.Location()), "timezone": from.Location().String(), "from": from, "until": to, "revision": s.revision, "schedule": v.list, "briefs": v.briefs, "limitReached": v.limited}, err
}
