package main

import (
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
)

type briefingInput struct {
	Game         string `json:"game,omitempty"`
	Date         string `json:"date,omitempty" jsonschema:"Local YYYY-MM-DD. Default is the next 24 hours."`
	Week         bool   `json:"week,omitempty" jsonschema:"Use seven days instead of one"`
	Timezone     string `json:"timezone,omitempty" jsonschema:"IANA timezone override"`
	Personalized bool   `json:"personalized,omitempty" jsonschema:"Apply saved sections, deadline horizon and pending-only filters without consuming scheduled reminders"`
	Scheduled    bool   `json:"scheduled,omitempty" jsonschema:"Only for an explicitly enabled client job. Apply preferences and advance this connection's separate deduplication state."`
	Incremental  bool   `json:"incremental,omitempty" jsonschema:"Request a first full snapshot with nextCursor. Pass cursor on later calls to receive only new or updated items."`
	Cursor       string `json:"cursor,omitempty" jsonschema:"Previous nextCursor for the same filters and connection. Never use for scheduled jobs."`
}
type briefTask struct {
	occurrence
	StartLocal time.Time `json:"startLocal"`
	EndLocal   time.Time `json:"endLocal"`
}

func (s *assistantSession) taskList(game string, from, to time.Time, current bool, sections []string) ([]briefTask, error) {
	if sections != nil && !slices.Contains(sections, "daily") && !slices.Contains(sections, "weekly") {
		return []briefTask{}, nil
	}
	p := s.prefs
	p.Games = maps.Clone(p.Games)
	for g := range p.Games {
		if !s.allowed(g) || game != "" && g != game || len(p.Games[g].Tasks) == 0 {
			delete(p.Games, g)
		}
	}
	if len(p.Games) == 0 {
		return []briefTask{}, nil
	}
	book, err := readCycles(s.tx)
	if err != nil {
		return nil, err
	}
	tasks, err := book.occurrences(s.tx, s.uid, p, from, to)
	if err != nil {
		return nil, err
	}
	result := []briefTask{}
	for _, t := range tasks {
		if current && (t.Start > s.at.Unix() || t.End <= s.at.Unix()) {
			continue
		}
		if sections != nil {
			k := "daily"
			if series := book[seriesKey(t.Game, t.Task)]; len(series) > 0 && series.at(t.Start).Days > 1 {
				k = "weekly"
			}
			if t.Done || !slices.Contains(sections, k) {
				continue
			}
		}
		result = append(result, briefTask{t, time.Unix(t.Start, 0).In(from.Location()), time.Unix(t.End, 0).In(from.Location())})
	}
	return result, nil
}
func (s *assistantSession) changes(game string, loc *time.Location) ([]toolResult, error) {
	rows, err := s.tx.Query("SELECT id,previous,current,at FROM subscription_changes WHERE uid=? AND seen=0 AND at>=? ORDER BY at DESC,id DESC", s.uid, s.at.Unix()-changeLifetime)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []toolResult{}
	for rows.Next() {
		var old, newRaw string
		var id, ts int64
		if err = rows.Scan(&id, &old, &newRaw, &ts); err != nil {
			return nil, err
		}
		before, current, ok := s.visibleChange(game, old, newRaw)
		if ok {
			result = append(result, toolResult{"id": id, "at": ts, "reason": changeReason(before.event(), current.event()), "before": displayStamp(before, loc), "current": displayStamp(current, loc), "url": s.origin + "/?event=" + current.ID})
			if len(result) >= 30 {
				break
			}
		}
	}
	return result, rows.Err()
}

// Use separate automatic and explicit streams. An ad hoc read, including
// a web preview, must never silence the user's next scheduled reminder.
type briefingDelta struct {
	previous map[string]bool
	current  map[string]bool
	filter   string
}

func (s *assistantSession) startDelta(in briefingInput, options briefingOptions) (*briefingDelta, error) {
	if !in.Incremental && in.Cursor == "" && !(in.Scheduled && options.Dedupe) {
		return nil, nil
	}
	cursor := in.Cursor
	in.Cursor = ""
	in.Incremental = false
	d := &briefingDelta{current: map[string]bool{}, filter: digest(pack([]any{in, options, s.games}))}
	var raw string
	if in.Scheduled {
		d.filter = "scheduled:" + d.filter
		err := s.tx.QueryRow("SELECT items FROM assistant_snapshots WHERE grant_id=? AND filter=? AND expires>? ORDER BY rowid DESC LIMIT 1", s.id, d.filter, s.at.Unix()).Scan(&raw)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
	} else if cursor != "" {
		if len(cursor) != 43 || s.tx.QueryRow("SELECT items FROM assistant_snapshots WHERE id=? AND grant_id=? AND filter=? AND expires>?", cursor, s.id, d.filter, s.at.Unix()).Scan(&raw) != nil {
			return nil, errCursor
		}
	}
	if raw != "" && json.Unmarshal([]byte(raw), &d.previous) != nil {
		return nil, errTool
	}
	return d, nil
}
func (s *assistantSession) saveDelta(d *briefingDelta) (string, error) {
	key := token()
	if strings.HasPrefix(d.filter, "scheduled:") {
		if _, err := s.tx.Exec("DELETE FROM assistant_snapshots WHERE grant_id=? AND filter=?", s.id, d.filter); err != nil {
			return "", err
		}
	}
	if _, err := s.tx.Exec("INSERT INTO assistant_snapshots(id,grant_id,filter,items,expires) VALUES(?,?,?,?,?)", key, s.id, d.filter, pack(d.current), s.at.Add(14*24*time.Hour).Unix()); err != nil {
		return "", err
	}
	_, err := s.tx.Exec("DELETE FROM assistant_snapshots WHERE rowid IN (SELECT rowid FROM assistant_snapshots WHERE grant_id=? AND (filter LIKE 'scheduled:%')=(? LIKE 'scheduled:%') ORDER BY rowid DESC LIMIT -1 OFFSET 64)", s.id, d.filter)
	return key, err
}
func deltaRows[T any](d *briefingDelta, list []T, identity func(T) any) []T {
	if d == nil {
		return list
	}
	return slices.DeleteFunc(list, func(entry T) bool {
		key := digest(pack(identity(entry)))
		d.current[key] = true
		return d.previous[key]
	})
}
func (s *assistantSession) briefing(in briefingInput) (toolResult, error) {
	opt := s.briefingPrefs.Settings
	custom := in.Scheduled || in.Personalized
	if custom && (in.Date != "" || in.Week) || in.Scheduled && (in.Cursor != "" || in.Incremental || in.Timezone != "" || in.Personalized) {
		return nil, errQuery
	}
	loc := s.zone(in.Timezone)
	days := 1
	if in.Week {
		days = 7
	}
	from, to, err := s.window(in.Date, "", days, loc)
	if err != nil {
		return nil, err
	}
	var sections []string
	if custom {
		sections = opt.Sections
		switch opt.Range {
		case "3d":
			to = from.AddDate(0, 0, 3)
		case "7d":
			to = from.AddDate(0, 0, 7)
		case "week":
			to = dayIn(from, loc).AddDate(0, 0, 7-(int(from.Weekday())+6)%7)
		default:
			to = from.Add(24 * time.Hour)
		}
	} else if in.Date == "" && !in.Week {
		to = from.Add(24 * time.Hour)
	}
	d, err := s.startDelta(in, opt)
	if err != nil {
		return nil, err
	}
	var drops []codeDrop
	if !custom || slices.Contains(sections, "codes") || slices.Contains(sections, "starts") || slices.Contains(sections, "deadlines") || slices.Contains(sections, "briefs") {
		drops, err = recentDrops(s.tx, s.at.Unix())
		if err != nil {
			return nil, err
		}
	}
	agenda, err := s.agenda(scheduleInput{Game: in.Game}, from, to, drops, true, sections)
	if err != nil {
		return nil, err
	}
	tasks, err := s.taskList(in.Game, from, to, in.Date == "" && !in.Week, sections)
	if err != nil {
		return nil, err
	}
	codes, changes := []toolResult{}, []toolResult{}
	if !custom || slices.Contains(sections, "codes") {
		_, codes, err = s.codes(drops, codesInput{Game: in.Game}, loc, true)
		if err != nil {
			return nil, err
		}
	}
	if !custom || slices.Contains(sections, "changes") {
		changes, err = s.changes(in.Game, loc)
		if err != nil {
			return nil, err
		}
	}
	tasks = deltaRows(d, tasks, func(v briefTask) any { return v.occurrence })
	agenda.list = deltaRows(d, agenda.list, func(v scheduleEntry) any {
		// An upcoming event can become a deadline in a later sliding window.
		return []any{v.Event, v.Sequence, v.Edge == "end"}
	})
	agenda.briefs = deltaRows(d, agenda.briefs, func(v noticeExcerpt) any { return v })
	codes = deltaRows(d, codes, func(v toolResult) any { return []any{v["drop"], v["id"], v["code"], v["reward"], v["end"]} })
	changes = deltaRows(d, changes, func(v toolResult) any { return v["id"] })
	count := len(tasks) + len(agenda.list) + len(agenda.briefs) + len(codes) + len(changes)
	result := toolResult{"generated": s.at.In(loc), "from": from, "until": to, "timezone": loc.String(), "revision": s.revision,
		"focus": groupFocus(agenda.list, from.Format(time.DateOnly), s.at, sections), "schedule": agenda.list, "limitReached": agenda.limited,
		"tasks": tasks, "taskTimes": "Unix seconds", "briefs": agenda.briefs, "codes": codes, "changes": changes, "canComplete": s.writable, "manage": s.origin + "/subscriptions/tasks",
		"empty": count == 0, "silent": count == 0 && custom && opt.SkipEmpty, "incremental": d != nil}
	if d != nil {
		cursor, err := s.saveDelta(d)
		if err != nil {
			return nil, err
		}
		if !in.Scheduled {
			result["nextCursor"] = cursor
		}
	}
	return result, nil
}
