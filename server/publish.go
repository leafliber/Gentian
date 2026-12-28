package main

import (
	"database/sql"
	"slices"
	"strings"
)

// Pair the strongest matches first, before letting a new phase claim the UID
// of an older phase whose title or dates happen to be similar.
func matchEvents(old, next []Event) map[int]int {
	type edge struct{ prev, next, score int }
	var edges []edge
	for i, ev := range next {
		for j, o := range old {
			if ev.Kind != o.Kind {
				continue
			}
			score := 0
			if normalize(o.Title) == normalize(ev.Title) {
				score += 16
			}
			if o.Start != "" && o.Start == ev.Start {
				score += 3
			}
			if o.End != "" && o.End == ev.End {
				score += 4
			}
			if o.Start == ev.Start && o.End == ev.End {
				score += 5
			}
			if len(old) == 1 && len(next) == 1 {
				score++
			}
			if score > 0 {
				edges = append(edges, edge{j, i, score})
			}
		}
	}
	slices.SortStableFunc(edges, func(a, b edge) int { return b.score - a.score })
	matched := map[int]int{}
	claimed := map[int]bool{}
	for _, v := range edges {
		if _, ok := matched[v.next]; !ok && !claimed[v.prev] {
			matched[v.next] = v.prev
			claimed[v.prev] = true
		}
	}
	return matched
}

func isCancelled(d Document, old, events []Event) bool {
	if (strings.Contains(d.Title, "取消") || strings.Contains(d.Title, "终止")) && !strings.Contains(d.Title, "取消资格") && !strings.Contains(d.Title, "取消延期") {
		return true
	}
	return max(len(old), len(events)) <= 1 && cancellation.MatchString(normalizeSentence(d.Text))
}
func normalizeSentence(s string) string {
	return strings.TrimSpace(strings.NewReplacer("已被", "已", "将被", "将", "现决定", "决定", "活动已正式", "活动已").Replace(s))
}

// An end-date correction may only give the new deadline, leaving the original
// range in the article. Do not infer a new start or attach it to multiple phases.
func applyCorrection(d Document, old, events []Event) []Event {
	if len(old) != 1 || len(events) > 1 {
		return events
	}
	if old[0].Kind == "live" || old[0].Kind == "version" {
		matches := pointCorrection.FindAllStringSubmatchIndex(d.Text, -1)
		if len(matches) != 1 {
			return events
		}
		m := matches[0]
		start := timestamp(d.Text[m[2]:m[3]], d.Reference)
		if start == "" || !validDateToken(d.Text, m[2], m[3]) || len(events) == 1 && events[0].Start != old[0].Start {
			return events
		}
		ev := old[0]
		ev.Title = d.Title
		ev.Start = start
		ev.Evidence = d.Text[m[0]:m[1]]
		ev.Method = "rules"
		ev.Cancelled, ev.Tentative, ev.ImageVerified = false, false, false
		return []Event{ev}
	}
	if old[0].End == "" {
		return events
	}
	ms := endCorrection.FindAllStringSubmatchIndex(d.Text, -1)
	if len(ms) == 0 {
		return events
	}
	m := ms[len(ms)-1]
	if !validDateToken(d.Text, m[2], m[3]) {
		return events
	}
	end := timestamp(d.Text[m[2]:m[3]], d.Reference)
	if end == "" || end < old[0].Start {
		return events
	}
	ev := old[0]
	if len(events) == 1 {
		if events[0].End == end && events[0].Start != "" {
			return events
		}
		if events[0].Tentative {
			return events
		}
		ev = events[0]
	}
	if ev.Start == "" && old[0].Start != "" && strings.Contains(normalize(d.Text), normalize(old[0].Evidence)) {
		ev.Start = old[0].Start
	}
	if ev.Start > end {
		return events
	}
	ev.End = end
	ev.Cancelled = false
	ev.Tentative = false
	ev.Evidence = d.Text[m[0]:m[1]]
	ev.Method = "rules"
	ev.ImageVerified = false
	return []Event{ev}
}

func publish(t *sql.Tx, d Document, events []Event, state string, edited bool, trace *parseTrace) error {
	old, e := fetchEvents(t, "WHERE doc=? ORDER BY json_extract(body,'$.start'),json_extract(body,'$.end'),id", d.ID)
	if e != nil {
		return e
	}
	cancelled := isCancelled(d, old, events)
	postponed := max(len(old), len(events)) <= 1 && uncertainTime.MatchString(d.Title+"。"+d.Text) && !pointCorrection.MatchString(d.Text)
	if cancelled || postponed {
		events = nil
	} else {
		events = applyCorrection(d, old, events)
	}
	matched := matchEvents(old, events)
	used := map[string]bool{}
	// Distinguish a previous result we kept from one the current run also
	// extracted. Neither changes the row's updated timestamp in SQLite.
	trace.Retained = []string{}
	put := func(before, ev Event) error {
		ev.Sequence, ev.Updated = 0, 0
		result, err := t.Exec(`INSERT INTO events(id,doc,body,sequence,updated) VALUES(?,?,?,0,?)
         ON CONFLICT(id) DO UPDATE SET body=excluded.body,sequence=sequence+1,updated=excluded.updated
         WHERE events.body<>excluded.body`, ev.ID, d.ID, pack(ev), now())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		if !edited {
			return nil
		}
		if before.ID != "" {
			ev.Sequence = before.Sequence + 1
		}
		change, err := recordChange(t, before, ev)
		if err != nil {
			return err
		}
		if change.Reason != "" {
			trace.Changes = append(trace.Changes, change)
		}
		return nil
	}
	for i, ev := range events {
		ev.Game, ev.Doc, ev.Cover = d.Game, d.ID, d.Cover
		var prior Event
		if j, ok := matched[i]; ok {
			prior = old[j]
			ev.ID = prior.ID
			if !prior.Tentative && ev.Tentative {
				// An unverified reading must never replace the last known dates.
				continue
			}
			used[ev.ID] = true
			if state == "retry" && prior.Method == "ai" && !prior.Tentative && ev.Start == prior.Start && ev.End == prior.End {
				trace.Retained = append(trace.Retained, prior.ID)
				continue
			}
		} else {
			ev.ID = d.ID + "-" + digest(ev.Kind + "|" + ev.Title + "|" + ev.Start + "|" + ev.End)[:16]
			if used[ev.ID] || slices.ContainsFunc(old, func(o Event) bool { return o.ID == ev.ID }) {
				ev.ID = d.ID + "-" + digest(pack(ev))[:16]
			}
			used[ev.ID] = true
		}
		if e = put(prior, ev); e != nil {
			return e
		}
	}
	for _, o := range old {
		if used[o.ID] || o.Cancelled {
			continue
		}
		ev := o
		switch {
		case cancelled:
			ev.Cancelled = true
			ev.Tentative = false
		case postponed:
			ev.Tentative = true
		case !edited || state == "retry":
			// A partial response, config change or model outage is not a withdrawal.
			trace.Retained = append(trace.Retained, o.ID)
			continue
		case o.ImageVerified || !strings.Contains(normalize(d.Title+d.Text), normalize(o.Evidence)):
			ev.Tentative = true
		default:
			trace.Retained = append(trace.Retained, o.ID)
			continue
		}
		if e = put(o, ev); e != nil {
			return e
		}
	}
	return nil
}
