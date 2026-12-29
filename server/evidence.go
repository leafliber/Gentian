package main

import (
	"regexp"
	"strings"
)

var (
	evidenceDate    = regexp.MustCompile(dateRE)
	versionPrefix   = regexp.MustCompile(`(?i)(?:版本|version|v)\s*$`)
	versionSuffix   = regexp.MustCompile(`(?i)^\s*(?:版本|version)`)
	excludedPrefix  = regexp.MustCompile(`(?:补偿(?:对象|范围|资格|领取)|资格截止|公告展示|预计(?:恢复|开服)|原定(?:于)?)[^。；！？]{0,18}$`)
	timeSuffix      = regexp.MustCompile(`^\s*\d{1,2}[:：]\d{2}`)
	rescheduled     = regexp.MustCompile(`(?:改为|调整为|变更为|调整至|延期至|推迟至|更正为|修正为|现定于|以[下此]列?时间为准)\s*[：:]?\s*$`)
	endCorrection   = regexp.MustCompile(`(?:(?:活动|截止时间|结束时间|结束日期|截止日期|活动时间|活动期限|活动期间|活动时长|卡池|祈愿|调频|跃迁|唤取|寻访|申领|星海唤舟)(?:现已|将|已|现)?(?:延长至|延长到|提前结束于)|(?:截止时间|结束时间|结束日期|截止日期)(?:现已|将|已|现)?(?:调整为|调整至|延期至|延至|改为|变更为|推迟至)|(?:^|[，。,！；])(?:现已|现)?延长至)[：: ]*(` + dateRE + `)`)
	pointCorrection = regexp.MustCompile(`(?:改为|调整为|延期至|延至|推迟至|提前至|变更为|更正为|调整至)[：: ]*(` + dateRE + `)`)
	uncertainTime   = regexp.MustCompile(`(?:时间|日期|开服|开放|具体安排).{0,12}(?:待定|另行通知|另行公布|暂未确定)|延期(?:举行|开放|开启)?[，。 ]*(?:具体|时间|另行|待定|$)`)
	cancellation    = regexp.MustCompile(`(?:本次|本期|该|本轮|上述|本场)?(?:活动|直播|前瞻节目|维护|卡池|祈愿|跃迁|调频|唤取|寻访|申领|星海唤舟|赛事)(?:现已|已|将|决定|正式|临时|确定|宣布|予以|将被|将于本日)?(?:取消|终止|停止举办)(?:[。！,，；\s]|$|公告)|(?:决定|现已|现|将)(?:取消|终止)(?:本次|本期|该|本轮)(?:活动|直播|维护|卡池|前瞻)`)
)

func validDateToken(text string, start, end int) bool {
	before, after := text[:start], text[end:]
	// Do not accept the tail of a longer number, a version number or a truncated clock.
	numeric := func(c byte) bool { return c >= '0' && c <= '9' }
	if start > 0 && numeric(text[start-1]) || end < len(text) && numeric(text[end]) {
		return false
	}
	if strings.HasPrefix(after, ":") && len(after) > 1 && numeric(after[1]) {
		return false
	}
	raw := text[start:end]
	if !strings.ContainsAny(raw, ":：") && timeSuffix.MatchString(after) {
		return false
	}
	if !strings.ContainsAny(raw, "年月/:：") && (versionSuffix.MatchString(after) || versionPrefix.MatchString(before)) {
		return false
	}
	return !excludedPrefix.MatchString(before)
}

func obsolete(text string, end int) bool {
	after := text[end:]
	if next := evidenceDate.FindStringIndex(after); next != nil && next[0] <= 85 && rescheduled.MatchString(after[:next[0]]) {
		return true
	}
	return false
}

// Prove that the entire date token occurs inside this particular quoted span.
// Searching for substrings would accept "1/2" inside "11/20", or drop a year.
func supportsDate(source, quote, raw string) bool {
	if raw == "" {
		return true
	}
	quote = normalize(quote)
	raw = normalize(raw)
	if quote == "" || !strings.Contains(quote, raw) {
		return false
	}
	for _, m := range evidenceDate.FindAllStringIndex(source, -1) {
		if normalize(source[m[0]:m[1]]) != raw || !validDateToken(source, m[0], m[1]) || obsolete(source, m[1]) {
			continue
		}
		for pos := 0; pos < len(quote); {
			i := strings.Index(quote[pos:], raw)
			if i < 0 {
				break
			}
			i += pos
			if strings.HasSuffix(normalize(source[:m[0]]), quote[:i]) && strings.HasPrefix(normalize(source[m[1]:]), quote[i+len(raw):]) {
				return true
			}
			pos = i + len(raw)
		}
	}
	return false
}

var (
	relativeOpening = regexp.MustCompile(`^(?:` + dateRE + `\s*)?(?:公测开服|开服|(?:版本)?更新(?:完成|维护)?)后$`)
	posterStart     = regexp.MustCompile(`(\d{1,2}/\d{1,2})\s*\[(\d{1,2}:\d{2})\](\s*开始)`)
	posterEnd       = regexp.MustCompile(`\[(\d{1,2}:\d{2})\]\s*(\d{1,2}/\d{1,2})(\s*结束)`)
)

func posterDateOrder(s string) string {
	s = posterStart.ReplaceAllString(s, "$1 $2$3")
	return posterEnd.ReplaceAllString(s, "$2 $1$3")
}

func checkSuggestion(d Document, s suggestion, image bool) (Event, string) {
	var zero Event
	// The season poster has a footnote with a maintenance clock but no
	// separate heading. Use a neutral label only for an explicit maintenance.
	if image && d.Game == "roco" && s.Kind == "version" && strings.Contains(s.Evidence, "维护") && strings.TrimSpace(s.Title) == "" {
		s.Title = "版本维护"
	}
	if d.Game == "planet" && s.Kind == "banner" && strings.Contains(d.Title, "星海唤舟") && strings.Contains(s.Title, "星海唤舟") && strings.Count(s.Title, "「") < 2 {
		s.Title = d.Title
	}
	if !validKind(s.Kind) || strings.TrimSpace(s.Title) == "" {
		return zero, "缺少活动名或类型不支持"
	}
	if normalize(s.Evidence) == "" || len([]rune(s.Evidence)) > 800 {
		return zero, "缺少日期原句或原句过长"
	}
	// The end clock of a maintenance window is an estimated return time,
	// never a second reminder. Only the independently supported start is used.
	if s.Kind == "version" || s.Kind == "live" {
		s.End = ""
	}
	// Keep the certain edge when the other side is relative to a release.
	if strings.TrimSpace(s.Start) == "即日起" || relativeOpening.MatchString(strings.TrimSpace(s.Start)) {
		s.Start = ""
	}
	if start := normalize(s.Start); start != "" && !strings.ContainsAny(start, ":：") {
		quote := normalize(s.Evidence)
		for _, suffix := range []string{"公测开服后", "开服后", "版本更新后", "版本更新维护后", "更新完成后", "更新维护后", "更新后"} {
			if strings.Contains(quote, start+suffix) {
				s.Start = ""
				break
			}
		}
	}
	switch strings.TrimSpace(s.End) {
	case "版本更新维护前", "版本维护前", "下个版本更新维护前":
		s.End = ""
	}
	if s.Start == "" && s.End == "" {
		return zero, "没有明确的起止日期"
	}
	source := d.Title + "\n" + d.Text
	inText := strings.Contains(normalize(source), normalize(s.Evidence))
	if !inText {
		if !image {
			return zero, "证据未在公告原文中找到"
		}
		source = s.Evidence
		if d.Game == "ak" {
			// The start clock is printed after the date on some banners, but
			// the deadline clock precedes the date. Keep the original quote.
			source = posterDateOrder(source)
			s.Start = posterDateOrder(s.Start)
			s.End = posterDateOrder(s.End)
		}
	}
	quote := s.Evidence
	if !inText {
		quote = source
	}
	for _, excluded := range []string{"补偿对象", "补偿范围", "补偿资格", "公告展示时间", "预计恢复", "预计开服"} {
		if strings.Contains(s.Evidence, excluded) {
			return zero, "非正式日程时间 · " + excluded
		}
	}
	ev := Event{Title: cut(strings.TrimSpace(s.Title), 96), Kind: s.Kind, Summary: cut(s.Summary, 220), Evidence: s.Evidence, Method: "ai", Tentative: !inText}
	// A brief must be traceable to the text, even if the date came from a poster.
	if brief := strings.TrimSpace(s.Brief); len([]rune(brief)) >= 8 && len([]rune(brief)) <= 100 && !strings.Contains(brief, "://") && strings.Contains(d.Text, brief) {
		ev.Brief = brief
	}
	for i, raw := range []string{s.Start, s.End} {
		if raw == "" {
			continue
		}
		label := []string{"开始", "结束"}[i]
		ref := d.Reference
		if i == 1 && ev.Start != "" {
			ref = ev.Start[:10]
		}
		ts := timestamp(raw, ref)
		if ts == "" {
			return zero, label + "日期或时刻无效，或缺少参考年份"
		}
		if !supportsDate(source, quote, raw) {
			return zero, label + "时间与完整原文日期不一致，或已被更正"
		}
		if i == 0 {
			ev.Start = ts
		} else {
			ev.End = ts
		}
	}
	if ev.End != "" && ev.Start > ev.End {
		return zero, "截止时间早于开始时间"
	}
	if ev.Kind == "version" || ev.Kind == "live" {
		if ev.Start == "" {
			return zero, "维护或直播缺少开始时间"
		}
		ev.End = ""
	}
	return ev, ""
}
