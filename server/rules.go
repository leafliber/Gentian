package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Attached to the public projection only. Original document rows and parser logs
// keep their independent identities and unmodified evidence.
type Check struct {
	Doc      string `json:"doc"`
	Title    string `json:"title"`
	Method   string `json:"method"`
	Evidence string `json:"evidence"`
}
type Event struct {
	CodeCategory  string   `json:"codeCategory,omitempty"`
	SourceTitle   string   `json:"sourceTitle,omitempty"`
	Brief         string   `json:"brief,omitempty"`
	Drop          string   `json:"drop,omitempty"`
	ReviewNote    string   `json:"reviewNote,omitempty"`
	Aliases       []string `json:"aliases,omitempty"`
	Checks        []Check  `json:"checks,omitempty"`
	ID            string   `json:"id"`
	Doc           string   `json:"doc"`
	Game          string   `json:"game"`
	Title         string   `json:"title"`
	Kind          string   `json:"kind"`
	Summary       string   `json:"summary"`
	Start         string   `json:"start"`
	End           string   `json:"end"`
	Evidence      string   `json:"evidence"`
	Cover         string   `json:"cover"`
	Method        string   `json:"method"`
	ImageVerified bool     `json:"imageVerified,omitempty"`
	Tentative     bool     `json:"tentative"`
	Cancelled     bool     `json:"cancelled"`
	Sequence      int      `json:"sequence"`
	Updated       int64    `json:"updated"`
}

func (ev Event) when() string {
	if ev.Start == "" {
		return ev.End
	}
	return ev.Start
}
func normalize(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

const dateRE = `(?:(?:20\d\d)[年/.-]\s*)?\d{1,2}[月/.-]\d{1,2}日?(?:\s*(?:(?:上午|下午|中午|凌晨|晚上)\s*)?\d{1,2}[:：]\d{2}(?:[:：]\d{2})?)?`

var stampRE = regexp.MustCompile(`^(?:(20\d\d)[年/.-]\s*)?(\d{1,2})[月/.-](\d{1,2})日?(?:\s*(?:(上午|下午|中午|凌晨|晚上)\s*)?(\d{1,2})[:：](\d{2})(?:[:：](\d{2}))?)?$`)

func timestamp(raw, ref string) string {
	m := stampRE.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return ""
	}
	var y, mo, d, h, mi, sec int
	for i, p := range []*int{&y, &mo, &d, nil, &h, &mi, &sec} {
		if p != nil {
			fmt.Sscanf(m[i+1], "%d", p)
		}
	}
	// Some Tencent posters use 24:00 for the end of the written day.
	midnight := h == 24 && mi == 0 && sec == 0 && m[4] == ""
	if midnight {
		h = 0
	}
	if mo < 1 || mo > 12 || d < 1 || h >= 24 || mi >= 60 || sec >= 60 {
		return ""
	}
	if m[4] != "" {
		if h > 12 {
			return ""
		}
		switch m[4] {
		case "下午", "晚上":
			if h == 0 || (m[4] == "晚上" && h == 12) {
				return ""
			}
			if h < 12 {
				h += 12
			}
		case "中午":
			if h == 1 || h == 2 {
				h += 12
			} else if h < 11 {
				return ""
			}
		case "凌晨":
			if h == 12 {
				h = 0
			}
		case "上午":
			if h == 0 {
				return ""
			}
		}
	}
	if y == 0 {
		base, e := time.ParseInLocation(time.DateOnly, ref, cn)
		if e != nil {
			return ""
		}
		y = base.Year()
		if int(base.Month())-mo > 6 {
			y++
		} else if mo-int(base.Month()) > 6 {
			y--
		}
	}
	ts := time.Date(y, time.Month(mo), d, h, mi, sec, 0, cn)
	if ts.Day() != d {
		return ""
	}
	if m[5] == "" {
		return ts.Format(time.DateOnly)
	}
	if midnight {
		ts = ts.AddDate(0, 0, 1)
	}
	return ts.Format(time.RFC3339)
}
func validKind(k string) bool { return k == "event" || k == "banner" || k == "live" || k == "version" }
func validateSuggestion(d Document, s suggestion, image bool) (Event, bool) {
	ev, reason := checkSuggestion(d, s, image)
	return ev, reason == ""
}
func appendUnique(events []Event, ev Event) []Event {
	for i, x := range events {
		if x.Kind == ev.Kind && x.Start == ev.Start && x.End == ev.End && x.Title == ev.Title {
			if x.Tentative && !ev.Tentative {
				events[i] = ev
			}
			return events
		}
	}
	return append(events, ev)
}

var (
	maintenance      = regexp.MustCompile(`更新(?:开始|维护)?时间[】〓：: ]*(` + dateRE + `)`)
	stream           = regexp.MustCompile(`(?:将于|直播时间|开启时间|节目时间|播出时间)[】〓：: ]*(` + dateRE + `)`)
	akMaintenance    = regexp.MustCompile(`(?:计划|预计)?将于\s*(` + dateRE + `)`)
	untilMaintenance = regexp.MustCompile(`(?:活动时间|开放时间|寻访时间|开启时间)[】〓：: ]*(` + dateRE + `)\s*(?:（(?:服务器时间|UTC\+8|北京时间)）)?\s*(?:~|～|至|-|—)\s*(?:本|下个)?版本(?:更新)?维护前`)
	rangeRE          = regexp.MustCompile(`((?:` + dateRE + `\s*)?(?:\d+(?:\.\d+)?\s*)?(?:(?:版本)?更新(?:完成|维护)?后|(?:公测)?开服后)|即日起|` + dateRE + `)\s*(?:（(?:服务器时间|UTC\+8|北京时间)）)?\s*(?:~|～|至|-|—)\s*(` + dateRE + `)`)
	phase            = regexp.MustCompile(`(预约时间|公布时间|游玩时间|投稿征集阶段|作品投稿期|作品评审期|赛季游玩期|赛季准备期|紊乱爆发期|整体活动时间|制作投稿期|奇域评审期|活动时间|开放时间|跃迁时间为|开启时间|获取奖励时限|限时折扣时间|「畅行券」生效时间为活动开启后首周)[】〓：: 自]*$`)
	salesWindow      = regexp.MustCompile(`(?:售卖|出售|礼包销售)时间[】〓：: ]*$`)
	banners          = regexp.MustCompile(`祈愿|跃迁|调频|限时频段|唤取|寻访|重构申领|星海唤舟`)
	skip             = regexp.MustCompile(`周边情报|优化|已知问题|常见问题|FAQ|补偿说明|商城|商店|礼包|防沉迷|公平运营|问题说明|组合包说明`)
)

func rules(d Document) []Event {
	out := []Event{}
	if skip.MatchString(d.Title) || d.Text == "" {
		return out
	}
	makeEvent := func(kind, title, start, end, evidence string) Event {
		from := timestamp(start, d.Reference)
		ref := d.Reference
		if from != "" {
			ref = from[:10]
		}
		return Event{Kind: kind, Title: cut(title, 100), Start: from, End: timestamp(end, ref), Evidence: evidence, Method: "rules"}
	}
	for _, one := range []struct {
		k     string
		re    *regexp.Regexp
		match bool
	}{
		{"version", akMaintenance, d.Game == "ak" && (strings.Contains(d.Title, "更新公告") || strings.Contains(d.Title, "维护公告"))},
		{"version", maintenance, strings.Contains(d.Title, "更新") || strings.Contains(d.Title, "版本") && strings.Contains(d.Text, "更新维护时间")}, {"live", stream, strings.Contains(d.Title, "前瞻") || strings.Contains(d.Title, "直播")},
	} {
		if !one.match {
			continue
		}
		if m := one.re.FindStringSubmatch(d.Text); m != nil {
			ev := makeEvent(one.k, d.Title, m[1], "", m[0])
			if ev.Start != "" && supportsDate(d.Text, m[0], m[1]) {
				return []Event{ev}
			}
		}
	}
	kind := "event"
	if banners.MatchString(d.Title) && !(d.Game == "endfield" && strings.Contains(d.Title, "叙事活动")) {
		kind = "banner"
	}
	matches := rangeRE.FindAllStringSubmatchIndex(d.Text, 40)
	if len(matches) == 2 && rescheduled.MatchString(d.Text[matches[0][1]:matches[1][0]]) {
		matches = matches[1:]
	}
	seen := map[string]bool{}
	for _, m := range matches {
		before := d.Text[:m[0]]
		if salesWindow.MatchString(before) {
			continue
		}
		title := d.Title
		if d.Game == "planet" && strings.Contains(title, "旅行季卡") {
			title = strings.Replace(title, "上线说明", "购买期", 1)
		}
		prefix := phase.FindStringSubmatch(before)
		if len(prefix) > 1 && len(matches) > 1 && prefix[1] != "活动时间" && prefix[1] != "跃迁时间为" {
			title += " · " + strings.TrimSuffix(prefix[1], "为活动开启后首周")
		}
		if kind == "banner" && strings.Contains(d.Title, "跃迁") && len(matches) > 1 {
			segment := before
			if offset := strings.LastIndex(before, "。"); offset >= 0 {
				segment = before[offset+len("。"):]
			}
			if strings.Contains(segment, "返场") {
				title += " · 返场"
			} else if strings.Contains(segment, "联动") {
				title += " · 联动"
			}
		}
		start, end := d.Text[m[2]:m[3]], d.Text[m[4]:m[5]]
		if strings.HasSuffix(start, "后") || start == "即日起" {
			start = ""
		}
		ev := makeEvent(kind, title, start, end, d.Text[m[0]:m[1]])
		if obsolete(d.Text, m[1]) || !validDateToken(d.Text, m[4], m[5]) || start != "" && !validDateToken(d.Text, m[2], m[3]) {
			continue
		}
		if ev.End == "" || start != "" && ev.Start == "" || ev.Start > ev.End {
			continue
		}
		key := ev.Start + "|" + ev.End
		if !seen[key] {
			seen[key] = true
			out = append(out, ev)
		}
	}
	for _, m := range untilMaintenance.FindAllStringSubmatch(d.Text, 12) {
		ev := makeEvent(kind, d.Title, m[1], "", m[0])
		if ev.Start != "" && supportsDate(d.Text, m[0], m[1]) {
			ev.Summary = "结束时间以版本维护安排为准。"
			out = appendUnique(out, ev)
		}
	}
	return out
}
