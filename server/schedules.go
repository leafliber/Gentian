package main

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

var recruitmentSuffix = regexp.MustCompile(`(?:复刻)?(?:限时)?寻访(?:复刻)?(?:即将)?开启$`)

var (
	announcementAction = regexp.MustCompile(`((?:即将|现已|已经|今日|即日)?(?:正式)?)(?:开启|开始|开放|结束|截止)[！!。]*$`)
	titleBoundary      = regexp.MustCompile(`[\s」】》”\]]$`)
	scheduleCategory   = regexp.MustCompile(`(?:(?:复刻|限定|限时|特许|重构|角色|武器|活动){0,2}(?:寻访|申领|祈愿|跃迁|调频|唤取|卡池|招募)(?:复刻|[0-9]+)?|(?:限时)?(?:复刻|活动))$`)
)

// A single schedule appears at both its opening and its deadline. Strip
// announcement verbs only at recognizable boundaries, after matching and
// deduplication. Names such as 收容，从骰开始 and phases such as 常驻开放 survive.
func scheduleTitle(kind, title string) string {
	if kind != "event" && kind != "banner" {
		return title
	}
	parts := strings.Split(title, " · ")
	out := parts[:0]
	for _, part := range parts {
		action := announcementAction.FindStringSubmatch(part)
		if action == nil {
			out = append(out, part)
			continue
		}
		prefix := strings.TrimSuffix(part, action[0])
		head := strings.TrimSpace(prefix)
		if head == "" {
			continue
		}
		if at := scheduleCategory.FindStringIndex(head); at != nil {
			if name := strings.TrimRight(head[:at[0]], " ·"); name != "" {
				head = name + " · " + head[at[0]:]
			}
		} else if action[1] == "" && !titleBoundary.MatchString(prefix) {
			head = part
		}
		out = append(out, head)
	}
	if len(out) == 0 {
		return title
	}
	return strings.Join(out, " · ")
}

func (ev Event) forDisplay() Event {
	if title := scheduleTitle(ev.Kind, ev.Title); title != ev.Title {
		if ev.SourceTitle == "" {
			ev.SourceTitle = ev.Title
		}
		ev.Title = title
	}
	return ev
}

func compactTitle(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// Only strip known display wrappers. Retain phase numbers, character names,
// new releases vs reruns and different banners with the same hours.
func listingTitle(e Event) string {
	t := normalize(e.Title)
	if e.Game == "ys" && e.Kind == "event" && strings.HasPrefix(t, "「") && !strings.Contains(t, "·") {
		if head, _, ok := strings.Cut(t, "」活动："); ok {
			t = head
		}
	}
	t = compactTitle(t)
	switch {
	case e.Game == "ak" && e.Kind == "banner":
		t = recruitmentSuffix.ReplaceAllString(t, "")
	case e.Game == "ak" && e.Kind == "event":
		if strings.HasSuffix(t, "限时复刻上架") {
			t = strings.TrimSuffix(t, "上架")
		}
	case e.Game == "endfield" && e.Kind == "event":
		for _, suffix := range []string{"限时挑战活动", "趣味活动", "挑战活动", "馈赠活动", "叙事活动", "限时活动", "签到活动"} {
			t = strings.TrimSuffix(t, suffix)
		}
	case e.Game == "ww" && e.Kind == "event":
		t = strings.TrimSuffix(t, "七日签到活动")
	case e.Game == "sr" && e.Kind == "event":
		t = strings.TrimSuffix(t, "游玩阶段")
	case e.Game == "roco" && e.Kind == "version":
		t = "版本维护"
	}
	if t == "" {
		return normalize(e.Title)
	}
	return t
}

func mergeSource(primary *Event, extra Event, method string) {
	if extra.ID != "" && extra.ID != primary.ID {
		primary.Aliases = append(primary.Aliases, extra.ID)
		primary.Aliases = append(primary.Aliases, extra.Aliases...)
	}
	if extra.Doc != primary.Doc {
		primary.Checks = append(primary.Checks, Check{extra.Doc, extra.Title, method, extra.Evidence})
	}
	primary.Checks = append(primary.Checks, extra.Checks...)
}
func (ev Event) owns(id string) bool { return ev.ID == id || slices.Contains(ev.Aliases, id) }

func sortSchedules(events []Event) {
	slices.SortStableFunc(events, func(a, b Event) int { return cmp.Or(strings.Compare(a.when(), b.when()), strings.Compare(a.ID, b.ID)) })
}

func coversEdge(known, candidate string) bool {
	return candidate == "" || known == candidate || len(candidate) == 10 && strings.HasPrefix(known, candidate+"T")
}

func duplicate(known, ev Event) bool {
	if known.Game != ev.Game || known.Cancelled || ev.Cancelled {
		return false
	}
	if ev.Method == "rules" && known.Method == "ai" && !known.Tentative && known.Doc == ev.Doc && known.Start == ev.Start && known.End == ev.End {
		// A retry can yield a named AI event alongside a rule using the article title.
		if known.Evidence == ev.Evidence && known.Evidence != "" || ev.Game == "ak" || ev.Game == "endfield" || ev.Game == "planet" {
			return true
		}
	}
	if known.Kind != ev.Kind {
		return false
	}
	a, b := listingTitle(known), listingTitle(ev)
	if a == b && known.Start == ev.Start && known.End == ev.End {
		return true
	}
	if known.Tentative {
		return false
	}
	if a == b && ev.Game == "roco" && ev.Kind == "event" && len(ev.Start) <= 10 && len(known.Start) <= 10 && (ev.Start == known.Start || ev.Start == "" || known.Start == "") {
		// Season previews sometimes use the open upper bound at 04:00.
		end, err := time.Parse(time.RFC3339, ev.End)
		if err == nil && end.Minute() == 0 && end.Second() == 0 && known.End == end.Add(-time.Minute).Format(time.RFC3339) {
			return true
		}
	}
	if !ev.Tentative || !coversEdge(known.Start, ev.Start) || !coversEdge(known.End, ev.End) || ev.Start == "" && ev.End == "" {
		return false
	}
	if a == b {
		return true
	}
	// A date label can omit the phase or the category suffix. Only match
	// explicit suffixes on that day's entry, never an arbitrary substring.
	if ev.Game == "endfield" && ev.Start != "" && !exactTime(ev) && len([]rune(b)) >= 3 && strings.HasPrefix(a, b) {
		return calendarSuffix.MatchString(strings.TrimPrefix(a, b))
	}
	return false
}

var calendarSuffix = regexp.MustCompile(`^(?:(?:限时|挑战|限时挑战)?活动|重构申领\d*|重构寻访\d*|特许寻访)?(?:第[一二三四五六七八九十0-9]+阶段)?$`)

// Keep IDs stable when an unrelated bulletin is re-fetched. Prefer precise,
// confirmed sources and the earlier of the two season deadline conventions.
func publicSchedules(all []Event) []Event {
	rank := func(e Event) int {
		n := 0
		if e.Tentative {
			n += 8
		}
		if e.Method == "rules" {
			n += 4
		}
		if !exactTime(e) {
			n += 2
		}
		if e.Start == "" && !(e.Game == "roco" && e.Kind == "event" && len(e.End) > 10) || e.End == "" {
			n++
		}
		return n
	}
	slices.SortStableFunc(all, func(a, b Event) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.End, b.End), strings.Compare(a.ID, b.ID))
	})
	out := make([]Event, 0, len(all))
	type edge struct{ game, day string }
	index := map[edge][]int{}
	for _, ev := range all {
		// Start-only and end-only labels are looked up on their known edge.
		k := edge{ev.Game, cut(ev.when(), 10)}
		lookup := k
		if ev.Game == "roco" && ev.Kind == "event" && len(ev.Start) <= 10 && len(ev.End) > 10 {
			lookup.day = cut(ev.End, 10)
		}
		match := -1
		for _, i := range index[lookup] {
			if duplicate(out[i], ev) {
				if match >= 0 && listingTitle(out[i]) != listingTitle(out[match]) && ev.Method != "rules" {
					match = -1
					break
				}
				match = i
			}
		}
		if match >= 0 {
			mergeSource(&out[match], ev, "同一日程合并")
			continue
		}
		index[k] = append(index[k], len(out))
		if end := cut(ev.End, 10); end != "" && end != k.day {
			key := edge{ev.Game, end}
			index[key] = append(index[key], len(out))
		}
		out = append(out, ev)
	}
	out = collapseBannerSummaries(out)
	out = combineOpeningMode(out)
	sortSchedules(out)
	return out
}

// When a named mode opens at the exact launch of its parent event, keep
// both labels on the same start reminder. Later modes are separate entries.
func combineOpeningMode(list []Event) []Event {
	type entry struct{ title, start string }
	parents := map[entry]int{}
	eligible := func(e Event) bool {
		return e.Game == "endfield" && e.Kind == "event" && !e.Cancelled && !e.Tentative && e.End == "" && len(e.Start) > 10
	}
	for i, e := range list {
		if eligible(e) && strings.HasSuffix(e.Title, "趣味活动") && strings.Contains(e.Evidence, "活动时间") {
			parents[entry{listingTitle(e), e.Start}] = i
		}
	}
	hidden := map[int]bool{}
	for i, e := range list {
		if !eligible(e) {
			continue
		}
		name, tail, ok := strings.Cut(e.Title, "（")
		mode := strings.TrimSuffix(tail, "）")
		if !ok || mode == "" || !strings.Contains(e.Evidence, "「"+mode+"」开放时间") {
			continue
		}
		if j, ok := parents[entry{compactTitle(name), e.Start}]; ok && i != j {
			list[j].Title += " · " + mode + "开放"
			mergeSource(&list[j], e, "玩法与主活动同时开放")
			hidden[i] = true
		}
	}
	for i := len(list) - 1; i >= 0; i-- {
		if hidden[i] {
			list = slices.Delete(list, i, i+1)
		}
	}
	return list
}

// A version overview may show several individual banners on a single row.
// Only suppress that row if all advertised groups can be accounted for.
// Individual character and weapon banners retain distinct IDs and reminders.
var featuredName = regexp.MustCompile("「([^」]{2,30})」")

func collapseBannerSummaries(list []Event) []Event {
	out := []Event{}
	hidden := map[int]bool{}
	for i, e := range list {
		if e.Kind != "banner" || e.Cancelled || len(e.End) != 10 || exactTime(e) {
			continue
		}
		names := featuredName.FindAllStringSubmatch(e.Title, -1)
		named := len(names) > 1 && strings.HasSuffix(compactTitle(e.Title), "限时UP")
		wish := e.Game == "ys" && strings.HasPrefix(e.Title, "祈愿信息") && strings.Contains(e.Summary, "角色与武器")
		if !named && !wish {
			continue
		}
		var members []int
		covered := map[string]bool{}
		var end string
		for j, v := range list {
			if v.Cancelled || v.Tentative || v.Kind != "banner" || v.Doc == e.Doc || v.Game != e.Game || !uniqueDay(v.End, e.End) || v.Start != "" && !coversEdge(v.Start, e.Start) || v.Start == "" && !strings.Contains(v.Evidence, "版本更新后") {
				continue
			}
			found := ""
			if wish && strings.Contains(v.Title, "祈愿") {
				if strings.Contains(v.Title, "神铸赋形") {
					found = "武器"
				} else {
					found = "角色"
				}
			}
			if named {
				for _, n := range names {
					if strings.Contains(v.Title+v.Summary, n[1]) {
						found = n[1]
						break
					}
				}
			}
			if found == "" {
				continue
			}
			if end != "" && end != v.End {
				members = nil
				break
			}
			end = v.End
			members = append(members, j)
			covered[found] = true
		}
		if len(members) < 2 || named && len(covered) != len(names) || wish && (!covered["角色"] || !covered["武器"]) {
			continue
		}
		for k, j := range members {
			// Resolve historical summary links once. Other members get the common
			// source as evidence without linking identities of distinct banners.
			source := e
			if k > 0 {
				source.ID = ""
			}
			mergeSource(&list[j], source, "卡池总览已按官方单池公告拆分")
		}
		hidden[i] = true
	}
	for i, ev := range list {
		if !hidden[i] {
			out = append(out, ev)
		}
	}
	return out
}
