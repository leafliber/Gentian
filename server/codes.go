package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A broadcast, its code batches and its redemption deadline have independent
// clocks. A programme can still be discovered after it has finished airing.
type giftCode struct {
	ID       string `json:"id"`
	Value    string `json:"value"`
	Reward   string `json:"reward,omitempty"`
	Released int64  `json:"released,omitempty"`
	Found    int64  `json:"found"`
	Revoked  bool   `json:"revoked,omitempty"`
}
type codeSource struct {
	Origin    string   `json:"origin,omitempty"`
	Community bool     `json:"community,omitempty"`
	Category  string   `json:"category,omitempty"`
	Reward    string   `json:"reward,omitempty"`
	Key       string   `json:"key"`
	Room      string   `json:"room,omitempty"`
	URL       string   `json:"url,omitempty"`
	Label     string   `json:"label"`
	At        int64    `json:"at"`
	Start     string   `json:"start,omitempty"`
	End       string   `json:"end,omitempty"`
	Evidence  string   `json:"evidence,omitempty"`
	Method    string   `json:"method,omitempty"`
	Withdrawn bool     `json:"withdrawn,omitempty"`
	Values    []string `json:"values,omitempty"`
}
type codeDrop struct {
	ReplacedBy string       `json:"replacedBy,omitempty"`
	Category   string       `json:"category,omitempty"`
	ID         string       `json:"id"`
	Game       string       `json:"game"`
	Version    string       `json:"version"`
	Start      string       `json:"start,omitempty"`
	End        string       `json:"end,omitempty"`
	Anchor     int64        `json:"anchor"`
	Revision   int          `json:"revision"`
	Updated    int64        `json:"updated"`
	Checked    int64        `json:"checked,omitempty"`
	Conflict   bool         `json:"conflict,omitempty"`
	Sources    []codeSource `json:"sources"`
	Codes      []giftCode   `json:"codes"`
}
type codeObservation struct {
	codeSource
	Version string
	Codes   []giftCode
}

const daySeconds = 86400

var dropIDPattern = regexp.MustCompile(`^codes-([a-z0-9]+)-[0-9a-f]{16}$`)
var versionCodeRE = regexp.MustCompile(`(?i)(?:^|[^\d.])v?(\d{1,2}\.\d{1,2})(?:\s*版本|前瞻|「|特别节目|特别直播|$)`)

func codeVersion(title string) string {
	if v := versionCodeRE.FindStringSubmatch(normalize(title)); v != nil {
		return v[1]
	}
	return ""
}
func (d codeDrop) title() string { return d.Version + " 版本前瞻" }

const (
	permanent = "permanent"
	welfare   = "welfare"
)

func (d codeDrop) categoryName() string {
	if d.Category == "" {
		return "live"
	}
	return d.Category
}
func (d codeDrop) boardPath() string {
	if d.Category == "" {
		return "/codes"
	}
	return "/codes?category=" + d.Category
}
func (d codeDrop) codeTitle() string {
	switch d.Category {
	case permanent:
		return "常驻兑换码"
	case welfare:
		return "活动福利码"
	default:
		return d.title() + "兑换码"
	}
}
func (d codeDrop) sourceLabel() string {
	if d.Category == "" {
		return "官方来源"
	}
	var community, official bool
	for _, s := range d.Sources {
		if s.Community {
			community = true
		} else {
			official = true
		}
	}
	if community && official {
		return "官方与社区"
	}
	if community {
		return "社区整理"
	}
	return "官方发布"
}
func (d codeDrop) active(at int64) bool {
	if d.ReplacedBy != "" {
		return false
	}
	if d.End != "" {
		if len(d.End) == 10 {
			return time.Unix(at, 0).In(cn).Format(time.DateOnly) <= d.End
		}
		t, e := time.Parse(time.RFC3339, d.End)
		return e == nil && at < t.Unix()
	}
	if d.Category == permanent {
		return true
	}
	if d.Category == welfare {
		return at < max(d.Checked, d.Anchor)+30*daySeconds
	}
	return at < d.Anchor+3*daySeconds
}
func (d codeDrop) available(at int64) bool {
	return d.active(at) && slices.ContainsFunc(d.Codes, func(c giftCode) bool { return !c.Revoked && c.Released <= at })
}
func loadDrops(q queryer, clause string, args ...any) ([]codeDrop, error) {
	rows, e := q.Query("SELECT body FROM code_drops "+clause+" ORDER BY anchor DESC,id", args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []codeDrop{}
	for rows.Next() {
		var raw string
		var d codeDrop
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &d); e != nil {
			return nil, e
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

// Never count a future release in user-facing lists, even if the clock moves
// backwards after ingestion. Keep revoked entries for withdrawal notices.
func (d codeDrop) publicAt(at int64) codeDrop {
	if !slices.ContainsFunc(d.Codes, func(c giftCode) bool { return c.Released > at }) {
		return d
	}
	d.Codes = slices.DeleteFunc(slices.Clone(d.Codes), func(c giftCode) bool { return c.Released > at })
	d.Sources = slices.Clone(d.Sources)
	for i := range d.Sources {
		d.Sources[i].Values = nil
	}
	return d
}
func publicDropByID(q queryer, id string) ([]codeDrop, error) {
	return loadDrops(q, `WHERE id=(SELECT coalesce(json_extract(body,'$.replacedBy'),id) FROM code_drops WHERE id=?)`, id)
}
func recentDrops(q queryer, at int64) ([]codeDrop, error) {
	list, err := loadDrops(q, `WHERE json_extract(body,'$.replacedBy') IS NULL AND
        (anchor>=? OR json_extract(body,'$.end')>=? OR json_extract(body,'$.category')='permanent'
        OR (json_extract(body,'$.checked')>=? AND json_extract(body,'$.end') IS NULL))`,
		at-60*daySeconds, sourceDate(at), at-60*daySeconds)
	for i, d := range list {
		list[i] = d.publicAt(at)
	}
	return list, err
}
func (o codeObservation) anchor() int64 {
	if t, e := time.Parse(time.RFC3339, o.Start); e == nil {
		return t.Unix()
	}
	return o.At
}
func (d codeDrop) hasSource(key string) bool {
	return slices.ContainsFunc(d.Sources, func(s codeSource) bool { return s.Key == key })
}

// Prefer official identities over title similarity. Never attach an
// ambiguous recap to a different stream just because the version is equal.
func campaignIndex(drops []codeDrop, o codeObservation) int {
	for i, d := range drops {
		if d.Version == o.Version && (d.hasSource(o.Key) || o.Room != "" && slices.ContainsFunc(d.Sources, func(s codeSource) bool { return s.Room == o.Room })) {
			return i
		}
	}
	found := -1
	for i, d := range drops {
		if d.Version != o.Version || o.anchor() < d.Anchor-7*daySeconds || o.anchor() > d.Anchor+7*daySeconds {
			continue
		}
		if o.Room != "" && slices.ContainsFunc(d.Sources, func(s codeSource) bool { return s.Room != "" && s.Room != o.Room }) {
			continue
		}
		if o.Start != "" && d.Start != "" && o.Start != d.Start && !strings.HasPrefix(o.Key, "event-") {
			continue
		}
		if found >= 0 {
			return -2
		}
		found = i
	}
	return found
}
func (d *codeDrop) apply(o codeObservation, at int64) {
	s := o.codeSource
	idx := slices.IndexFunc(d.Sources, func(prev codeSource) bool { return prev.Key == s.Key })
	if idx >= 0 {
		prev := d.Sources[idx]
		// Keep the original calendar boundary for a cancellation tombstone.
		if s.Withdrawn && s.End == "" {
			s.End = prev.End
		}
		// The upstream can return empty slots when the stream closes.
		if !s.Withdrawn && len(o.Codes) == 0 && len(prev.Values) > 0 {
			s.Values = prev.Values
		}
		if strings.HasPrefix(s.Key, "live-") && !s.Withdrawn {
			s.Values = slices.Clone(prev.Values)
		}
	}
	for _, c := range o.Codes {
		if !validCode(c.Value) || c.Released > at {
			continue
		}
		if !slices.Contains(s.Values, c.Value) {
			s.Values = append(s.Values, c.Value)
		}
		n := slices.IndexFunc(d.Codes, func(x giftCode) bool { return x.Value == c.Value })
		if n < 0 {
			c.ID = "gift-" + digest(d.ID + "|" + c.Value)[:24]
			c.Found = at
			d.Codes = append(d.Codes, c)
		} else {
			if c.Reward != "" {
				d.Codes[n].Reward = c.Reward
			}
			if (c.Released > 0 || strings.HasPrefix(s.Key, "comment-")) && (strings.HasPrefix(s.Key, "live-") || !slices.ContainsFunc(d.Sources, func(src codeSource) bool {
				return strings.HasPrefix(src.Key, "live-") && slices.Contains(src.Values, c.Value)
			})) {
				d.Codes[n].Released = c.Released
			}
		}
	}
	if idx < 0 {
		d.Sources = append(d.Sources, s)
	} else {
		d.Sources[idx] = s
	}
	// Official programme announcements outrank room warm-up times.
	d.Start, d.End, d.Conflict = "", "", false
	var revoked bool
	for _, source := range d.Sources {
		if source.Start != "" && (d.Start == "" || strings.HasPrefix(source.Key, "event-")) {
			d.Start = source.Start
		}
		revoked = revoked || source.Withdrawn
		if source.End != "" {
			// A day and a precise time on that day corroborate one another.
			if len(d.End) == 10 && strings.HasPrefix(source.End, d.End+"T") {
				d.End = source.End
			}
			if len(source.End) == 10 && strings.HasPrefix(d.End, source.End+"T") {
				continue
			}
			if d.End != "" && d.End != source.End {
				d.Conflict = true
			}
			d.End = source.End
		}
	}
	if d.Conflict {
		d.End = ""
	}
	if t, e := time.Parse(time.RFC3339, d.Start); e == nil {
		d.Anchor = t.Unix()
	}
	for i, c := range d.Codes {
		d.Codes[i].Revoked = revoked || !slices.ContainsFunc(d.Sources, func(src codeSource) bool { return slices.Contains(src.Values, c.Value) })
	}
}
func (a *App) saveObservations(game string, obs []codeObservation, at int64) (int, int, error) {
	t, e := a.db.Begin()
	if e != nil {
		return 0, 0, e
	}
	defer t.Rollback()
	drops, e := loadDrops(t, "WHERE game=? AND json_extract(body,'$.category') IS NULL", game)
	if e != nil {
		return 0, 0, e
	}
	before := map[string]codeDrop{}
	for _, d := range drops {
		before[d.ID] = d
	}
	// Clone before mutating nested slices used to detect actual changes.
	for i := range drops {
		drops[i].Codes = slices.Clone(drops[i].Codes)
		drops[i].Sources = slices.Clone(drops[i].Sources)
	}
	ambiguous := 0
	for _, o := range obs {
		if o.Key == "" || o.Version == "" || o.anchor() <= 0 {
			continue
		}
		i := campaignIndex(drops, o)
		if i == -2 {
			ambiguous++
			continue
		}
		if i < 0 {
			i = len(drops)
			drops = append(drops, codeDrop{ID: "codes-" + game + "-" + digest(o.Version + "|" + o.Key)[:16], Game: game, Version: o.Version, Anchor: o.anchor(), Codes: []giftCode{}})
		}
		drops[i].apply(o, at)
	}
	added := 0
	for _, d := range drops {
		prev := before[d.ID]
		if pack(prev) == pack(d) {
			continue
		}
		fresh := d.Codes[len(prev.Codes):]
		// If a community list was quicker than the broadcaster, keep the
		// original gift ID (including browser marks) and retire the duplicate.
		for i := range fresh {
			old, err := loadDrops(t, "WHERE id=?", rewardID(game, fresh[i].Value))
			if err != nil {
				return 0, 0, err
			}
			if len(old) == 1 && old[0].ReplacedBy == "" {
				previous := old[0]
				fresh[i].ID = previous.Codes[0].ID
				fresh[i].Found = previous.Codes[0].Found
				previous.ReplacedBy = d.ID
				if e = writeDrop(t, &previous, at, "已归入"+d.codeTitle()); e != nil {
					return 0, 0, e
				}
			}
		}
		added += len(fresh)
		note := fmt.Sprintf("新增 %d 条，已有 %d 条", len(fresh), len(prev.Codes))
		if d.Conflict {
			note += " · 截止时间冲突，暂停截止提醒"
		}
		if e = writeDrop(t, &d, at, note); e != nil {
			return 0, 0, e
		}
		if len(fresh) > 0 && d.available(at) {
			if e = queueCodes(t, d, fresh, len(prev.Codes) == 0, at); e != nil {
				return 0, 0, e
			}
		}
	}
	return added, ambiguous, t.Commit()
}
func (d codeDrop) matches(ev Event) bool {
	if d.Category != "" || d.Game != ev.Game || ev.Kind != "live" {
		return false
	}
	if d.hasSource("event-" + ev.ID) {
		return true
	}
	v := codeVersion(ev.Title)
	return d.Start != "" && d.Start == ev.Start && (v == "" || v == d.Version)
}
func (d codeDrop) deadline() Event {
	method := "official"
	summary := "打开场次查看兑换码、奖励和最新状态。"
	if d.Category != "" {
		summary = d.sourceLabel() + " · 打开查看兑换码、奖励和最新状态。"
		if d.sourceLabel() == "社区整理" {
			method = "community"
		}
	}
	return Event{ID: d.ID, Drop: d.ID, Game: d.Game, Title: d.codeTitle(), CodeCategory: d.Category, Kind: "code", Method: method, End: d.End,
		Updated: d.Updated, Sequence: d.Revision, Summary: summary, Cancelled: len(d.Codes) > 0 && !slices.ContainsFunc(d.Codes, func(c giftCode) bool { return !c.Revoked })}
}
func projectDrops(events []Event, drops []codeDrop) []Event {
	for _, d := range drops {
		linked := false
		for i, ev := range events {
			if d.matches(ev) {
				events[i].Drop = d.ID
				// Keep per-programme reminders if the client announcement
				// arrives after the public preview was already projected.
				if alias := d.ID + "-live"; ev.ID != alias && !slices.Contains(ev.Aliases, alias) {
					events[i].Aliases = append(events[i].Aliases, alias)
				}
				linked = true
			}
		}
		if !linked && d.Start != "" {
			events = append(events, Event{ID: d.ID + "-live", Drop: d.ID, Kind: "live", Game: d.Game, Title: d.title() + "特别节目", Start: d.Start, Updated: d.Updated, Sequence: d.Revision, Method: "official"})
		}
		if d.End != "" && len(d.Codes) > 0 {
			events = append(events, d.deadline())
		}
	}
	sortSchedules(events)
	return events
}
