package main

import (
	"maps"
	"slices"
	"strings"
	"time"
)

type codesInput struct {
	Category string `json:"category,omitempty" jsonschema:"Filter by live, permanent or welfare. Omit for all."`
	Game     string `json:"game,omitempty"`
	Drop     string `json:"drop,omitempty" jsonschema:"Optional single code drop ID"`
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA time zone"`
	History  bool   `json:"history,omitempty" jsonschema:"Include expired, withdrawn and unknown history"`
}

func currentDrop(q queryer, id, game string, at int64) (codeDrop, error) {
	list, err := loadDrops(q, "WHERE id=? AND game=?", id, game)
	if err != nil {
		return codeDrop{}, err
	}
	if len(list) != 1 || !list[0].active(at) || list[0].Conflict || withdrawnDrop(list[0]) {
		return codeDrop{}, errOutdated
	}
	return list[0], nil
}

func withdrawnDrop(d codeDrop) bool {
	return len(d.Codes) > 0 && !slices.ContainsFunc(d.Codes, func(c giftCode) bool { return !c.Revoked })
}
func dropStatus(d codeDrop, at int64) string {
	switch {
	case withdrawnDrop(d):
		return "已撤回"
	case d.Conflict:
		return "截止时间有冲突"
	case !d.active(at):
		if d.End == "" {
			return "时效未知"
		}
		return "已过期"
	case d.available(at):
		return "已公布"
	case timeEdge(d.Start, false).Unix() > at:
		return "即将开播"
	default:
		return "等待发码"
	}
}
func (s *assistantSession) listCodes(in codesInput) (toolResult, error) {
	loc := s.zone(in.Timezone)
	if loc == nil || !slices.Contains([]string{"", "live", permanent, welfare}, in.Category) || in.Game != "" && (!s.allowed(in.Game) || findGame(in.Game).ID == "") {
		return nil, errQuery
	}
	drops, err := recentDrops(s.tx, s.at.Unix())
	if err != nil {
		return nil, err
	}
	views, _, err := s.codes(drops, in, loc, false)
	return toolResult{"drops": views, "timezone": loc.String(), "generated": s.at.In(loc), "manage": s.origin + "/codes"}, err
}

// Build the full per-programme view and a compact, flat, pending-only view
// from the same sources. Do not imply a server-side redemption.
func (s *assistantSession) codes(drops []codeDrop, in codesInput, loc *time.Location, personal bool) ([]toolResult, []toolResult, error) {
	marks, err := readCodeMarks(s.tx, s.uid)
	if err != nil {
		return nil, nil, err
	}
	at := s.at.Unix()
	views, pending := []toolResult{}, []toolResult{}
	sorted := slices.Clone(drops)
	expiry := func(d codeDrop) int64 {
		if d.Conflict || d.End == "" || !d.active(at) || withdrawnDrop(d) {
			return 1 << 62
		}
		return timeEdge(d.End, true).Unix()
	}
	slices.SortStableFunc(sorted, func(a, b codeDrop) int { return int(expiry(a) - expiry(b)) })
	for _, d := range sorted {
		if in.Category != "" && in.Category != d.categoryName() || !s.allowed(d.Game) || in.Game != "" && in.Game != d.Game || in.Drop != "" && in.Drop != d.ID {
			continue
		}
		sub := s.followsDrop(d)
		if personal && !sub || !in.History && (!d.active(at) || withdrawnDrop(d)) {
			continue
		}
		sources := []toolResult{}
		for _, src := range d.Sources {
			if !src.Withdrawn && (strings.HasPrefix(src.URL, "https://") || src.URL == "" && src.Origin != "") {
				sources = append(sources, toolResult{"label": src.Label, "url": src.URL, "community": src.Community, "origin": src.Origin})
			}
		}
		status := dropStatus(d, at)
		view := toolResult{"game": d.Game, "drop": d.ID, "version": d.Version, "category": d.categoryName(), "source": d.sourceLabel(), "revision": d.Revision, "status": status, "start": localStamp(d.Start, loc), "sources": sources, "url": s.origin + d.boardPath(), "end": ""}
		switch {
		case d.Conflict:
			view["precision"] = "冲突"
		case d.Category == permanent:
			view["precision"] = "长期收录"
		case d.End == "":
			view["precision"] = "未公布"
		case len(d.End) == 10:
			view["precision"] = "仅日期 · 北京时间"
			view["end"] = d.End
		default:
			view["precision"] = "时刻"
			view["end"] = localStamp(d.End, loc)
			if left := timeEdge(d.End, true).Unix() - at; left > 0 && !withdrawnDrop(d) {
				view["remainingSeconds"] = left
			}
		}
		gifts := []toolResult{}
		for _, c := range d.Codes {
			if !published(c, at) {
				continue
			}
			gift := toolResult{"id": c.ID, "code": c.Value, "reward": c.Reward, "done": marks[c.ID]}
			gifts = append(gifts, gift)
			if personal && !marks[c.ID] && status == "已公布" {
				entry := maps.Clone(view)
				maps.Copy(entry, gift)
				pending = append(pending, entry)
			}
		}
		_, override := s.prefs.DropRules[d.ID]
		view["codes"] = gifts
		view["rule"] = s.prefs.dropPrefs(d)
		view["override"] = override
		view["subscribed"] = sub
		view["canMark"] = sub && status == "已公布" && s.can(codeScope)
		views = append(views, view)
	}
	return views, pending, nil
}
