package main

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Both representations are built from the same facts, never from a push
// notification or by stripping the HTML. Keep all links on this instance.
type mailMessage struct {
	Subject string `json:"subject"`
	Preview string `json:"preview"`
	Text    string `json:"text"`
	HTML    string `json:"html"`
}

type mailLine struct {
	Label, Value, Detail string
}

type mailContent struct {
	Subject, Preview, Badge, Tone string
	Context, Heading, Intro       string
	OTP                           string
	Highlight                     mailLine
	Previous                      []string
	Rows                          []mailLine
	Codes                         []giftCode
	Note, Action                  string
	Items                         []mailSection
	category                      string
}

// Each section keeps its own details and destination. Only the envelope,
// branding and subscription management link are shared.
type mailSection struct {
	mailContent
	Path string
}

type mailView struct {
	mailContent
	Site, Link, Manage string
}

//go:embed emails/message.html
var mailHTML string

// Export of web/public/mark.svg. The MIME part travels with the message.
//
//go:embed emails/mark.png
var mailMark []byte

// html/template strips comments, including Outlook's conditional tables.
// Only these two fixed fragments may bypass escaping. All data stays escaped.
var mailTemplate = template.Must(template.New("mail").Funcs(template.FuncMap{
	"outlookStart": func() template.HTML {
		return `<!--[if mso]><table role="presentation" width="576" cellpadding="0" cellspacing="0" border="0"><tr><td><![endif]-->`
	},
	"outlookEnd": func() template.HTML { return `<!--[if mso]></td></tr></table><![endif]-->` },
}).Parse(mailHTML))

func mailCopy(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return ' '
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, value)
	value = strings.Join(strings.Fields(value), " ")
	if short := cut(value, limit); short != value {
		return short + "…"
	}
	return value
}

func (m mailContent) render(origin, path string) (mailMessage, error) {
	v := mailView{mailContent: m, Site: origin}
	if path != "" {
		v.Link = origin + path
	}
	if path != "" || len(m.Items) > 0 {
		v.Manage = origin + "/subscriptions"
	}
	var html strings.Builder
	if err := mailTemplate.Execute(&html, v); err != nil {
		return mailMessage{}, err
	}
	return mailMessage{mailCopy(m.Subject, 72), m.Preview, v.text(), html.String()}, nil
}

func (v mailView) text() string {
	var b strings.Builder
	line := func(s string) {
		if s != "" {
			b.WriteString(s + "\n")
		}
	}
	line("Gentian · " + v.Badge + "\n")
	v.writeDetails(line)
	for i, item := range v.Items {
		line(fmt.Sprintf("\n%d. %s", i+1, item.Badge))
		item.writeDetails(line)
		line(item.Action)
		line(v.Site + item.Path)
	}
	if v.Link != "" {
		line("\n" + v.Action)
		line(v.Link)
	}
	if v.Manage != "" {
		line("\n管理订阅或关闭邮件提醒")
		line(v.Manage)
	}
	line("\nGentian · " + v.Site)
	return b.String()
}

func (v mailContent) writeDetails(line func(string)) {
	line(v.Context)
	line(v.Heading)
	line(v.Intro)
	if v.OTP != "" {
		line("\n" + v.OTP + "\n")
		line("5 分钟内有效，仅限本次操作。")
	}
	if h := v.Highlight; h.Value != "" {
		line("\n" + h.Label)
		line(h.Value)
		line(h.Detail)
	}
	if len(v.Previous) > 0 {
		line("原安排  " + strings.Join(v.Previous, " 至 "))
	}
	for _, r := range v.Rows {
		line("\n" + r.Label + " · " + r.Value)
		line(r.Detail)
	}
	if len(v.Codes) != 0 {
		line("\n兑换码")
		for _, c := range v.Codes {
			line(c.Value)
			line(c.Reward)
		}
	}
	if v.Note != "" {
		line("\n" + v.Note)
	}
}

func digestMail(items []mailSection) mailContent {
	// Put deadlines, cancellations and earlier times first. Use the
	// Beijing timestamps already formatted to the source's precision.
	priority := func(item mailSection) int {
		switch {
		case item.Tone == "urgent":
			return 0
		case item.Highlight.Value != "":
			return 1
		default:
			return 2
		}
	}
	slices.SortStableFunc(items, func(a, b mailSection) int {
		return cmp.Or(priority(a)-priority(b), cmp.Compare(a.Highlight.Value, b.Highlight.Value),
			cmp.Compare(a.Context, b.Context), cmp.Compare(a.Heading, b.Heading), cmp.Compare(a.Path, b.Path))
	})
	// For an all-schedule digest, distinguish starts from deadlines.
	// Codes and tasks can each contain a list, so count those as groups.
	schedulesOnly := !slices.ContainsFunc(items, func(item mailSection) bool { return item.category != "日程" })
	counts := make(map[string]int)
	var groups []string
	for i, item := range items {
		label := "条" + item.category
		switch item.category {
		case "日程":
			items[i].Note = ""
			if schedulesOnly {
				label = "条" + item.Badge
			}
		case "兑换码":
			label = "组兑换码"
		case "周期任务":
			label = "组任务"
		}
		if counts[label] == 0 {
			groups = append(groups, label)
		}
		counts[label]++
	}
	for i, label := range groups {
		groups[i] = fmt.Sprintf("%d %s", counts[label], label)
	}
	title := fmt.Sprintf("%d 条订阅提醒", len(items))
	summary := strings.Join(groups, " · ")
	first := items[0]
	return mailContent{
		Subject: "Gentian · " + title + "｜" + summary,
		Preview: mailCopy(first.Badge+" · "+first.Context+" "+first.Heading+"  "+first.Preview, 100),
		Badge:   "订阅汇总", Heading: title, Intro: summary, Items: items,
	}
}

func (a *App) sendMail(ctx context.Context, cfg smtpConfig, to, path string, content mailContent) error {
	msg, err := content.render(a.origin, path)
	if err != nil {
		return smtpError("无法生成邮件内容")
	}
	return a.mail(ctx, cfg, to, msg)
}

func verificationMail(code string, bind bool) mailContent {
	purpose, page := "登录", "登录页面"
	if bind {
		purpose, page = "绑定邮箱", "绑定邮箱的页面"
	}
	return mailContent{
		Subject: "Gentian " + purpose + "验证码", Badge: "账号验证",
		Preview: "请在发起操作的页面完成验证。验证码 5 分钟内有效，请勿转发。",
		Heading: "你的" + purpose + "验证码", OTP: code,
		Intro: "请在" + page + "输入下方 6 位数字。",
		Note:  "请勿将验证码告诉任何人。若非本人操作，忽略此邮件即可。",
	}
}

func testMail(origin string, tls bool, at time.Time) mailContent {
	security := "STARTTLS"
	if tls {
		security = "隐式 TLS"
	}
	return mailContent{
		Subject: "Gentian · 邮件服务测试", Badge: "邮件服务测试", Tone: "success",
		Preview: "测试邮件已送达。当前表单的发送设置可用。",
		Heading: "测试邮件已送达",
		Intro:   "Gentian 已使用本次填写的 SMTP 设置，将测试邮件发送到这个邮箱。",
		Rows: []mailLine{
			{Label: "发送站点", Value: origin},
			{Label: "发送时间", Value: mailTime(at) + "（北京时间）"},
			{Label: "连接加密", Value: security},
		},
		Note: "本次测试不会保存配置或更改订阅。要让设置生效，请回到「邮件服务」保存。",
	}
}

func mailTime(t time.Time) string {
	if t.Second() != 0 {
		return t.In(cn).Format("2006-01-02 15:04:05")
	}
	return t.In(cn).Format("2006-01-02 15:04")
}

func mailDate(raw string) string {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return mailTime(t)
	}
	if _, err := time.Parse(time.DateOnly, raw); err == nil {
		return raw
	}
	return ""
}

func scheduleMail(ev Event, d due) mailContent {
	game := findGame(ev.Game).Name
	name := mailCopy(scheduleTitle(ev.Kind, ev.Title), 96)
	kind := map[string]string{"event": "限时活动", "banner": "限时卡池", "version": "版本更新", "live": "前瞻直播"}[ev.Kind]
	action, tone, detail := "开始", "", ""
	if d.label == "结束" {
		action, tone = "截止", "urgent"
		if ev.Kind == "live" || ev.Kind == "version" {
			action = "结束"
		}
	} else {
		switch ev.Kind {
		case "live":
			action = "开播"
		case "version":
			action = "更新"
		}
		if end := mailDate(ev.End); end != "" && ev.Start != ev.End {
			label := "截止时间"
			if ev.Kind == "live" || ev.Kind == "version" {
				label = "结束时间"
			}
			detail = label + "  " + end
		}
	}
	m := mailContent{
		category: "日程",
		Subject:  game + " · " + d.at.In(cn).Format("01/02 15:04") + " " + action + "｜" + name,
		Preview:  "北京时间 " + mailTime(d.at) + " " + action + "。可在 Gentian 查看完整日程。",
		Badge:    "即将" + action, Tone: tone, Context: game + "  /  " + kind, Heading: name,
		Highlight: mailLine{action + "时间 · 北京时间", mailTime(d.at), detail},
		Action:    "查看日程详情",
	}
	if brief := mailCopy(ev.Brief, 110); brief != "" && brief != name && !strings.Contains(brief, "://") {
		m.Intro = brief
	}
	if ev.Kind == "event" || ev.Kind == "banner" {
		m.Note = "在日程中标记完成后，这一项将不再提醒。"
	}
	return m
}

func changeMail(old, ev Event) mailContent {
	game, reason := findGame(ev.Game).Name, changeReason(old, ev)
	name := mailCopy(scheduleTitle(ev.Kind, ev.Title), 96)
	m := mailContent{
		category: "变更",
		Subject:  game + " · " + reason + "｜" + name,
		Badge:    reason, Context: game + "  /  订阅变动", Heading: name,
		Highlight: mailLine{Label: "最新安排 · 北京时间", Value: timeLabel(ev)},
		Action:    "查看日程详情",
	}
	if ev.Cancelled || ev.Tentative {
		m.Highlight.Label = "当前状态"
	} else if start, end := mailDate(ev.Start), mailDate(ev.End); start != "" && end != "" {
		m.Highlight = mailLine{"开始时间 · 北京时间", start, "截止时间  " + end}
	}
	if old.ID != "" {
		m.Previous = []string{timeLabel(old)}
		if !old.Cancelled && !old.Tentative && old.Start != "" && old.End != "" {
			m.Previous = []string{mailDate(old.Start), mailDate(old.End)}
		}
	}
	switch reason {
	case "日程取消":
		m.Tone, m.Intro = "urgent", "这项日程已取消，原定提醒已停止。"
	case "原时间已撤回":
		m.Tone, m.Intro = "urgent", "原定时间已撤回，新的时间仍待确认。"
	case "日程恢复":
		m.Tone, m.Intro = "success", "这项日程已恢复，请按最新时间安排。"
	case "时间已确认":
		m.Tone, m.Intro = "success", "这项日程的时间已确定。"
	case "新增日程":
		m.Intro = "你订阅的游戏增加了一项日程。"
	case "时间变更":
		m.Intro = "日程时间有调整，请留意新的安排。"
		// Compare like precision only. When just one edge moves, draw
		// attention to that edge instead of repeating two entire ranges.
		if old.Start == ev.Start && old.End != ev.End {
			m.describeMove("截止", old.End, ev.End)
		} else if old.End == ev.End && old.Start != ev.Start {
			m.describeMove("开始", old.Start, ev.Start)
		}
	}
	m.Preview = m.Intro
	if !ev.Cancelled && !ev.Tentative {
		when := m.Highlight.Value
		if m.Highlight.Detail != "" {
			when = timeLabel(ev)
		}
		m.Preview += " " + when + "（北京时间）"
	}
	return m
}

func (m *mailContent) describeMove(label, before, after string) {
	a, b := mailDate(before), mailDate(after)
	if a == "" || b == "" || (len(a) == 10) != (len(b) == 10) || a == b {
		return
	}
	move := "延后"
	if b < a {
		move, m.Tone = "提前", "urgent"
	}
	m.Intro = label + "时间已" + move + "，请按新时间安排。"
	m.Highlight = mailLine{Label: "新的" + label + "时间 · 北京时间", Value: b}
	m.Previous = []string{a}
}

func tasksMail(group []occurrence, cfg routineSettings) mailContent {
	loc, zone := cfg.location(), cfg.Zone
	if loc == nil || zone == "" || zone == serverZone {
		loc, zone = cn, "北京时间"
	}
	title := fmt.Sprintf("还有 %d 项周期任务待完成", len(group))
	m := mailContent{
		category: "周期任务",
		Subject:  "Gentian · " + title,
		Badge:    "周期任务", Heading: title, Intro: "以下为本期截止时间，按" + zone + "显示。",
		Note: "勾选后本期不再提醒，下期自动重置。", Action: "打开任务清单",
	}
	for _, item := range group[:min(12, len(group))] {
		m.Rows = append(m.Rows, mailLine{
			Label: findGame(item.Game).Name, Value: mailCopy(item.Title, 64),
			Detail: time.Unix(item.End, 0).In(loc).Format("01/02 15:04") + " 截止",
		})
	}
	if len(m.Rows) > 0 {
		first := m.Rows[0]
		m.Preview = first.Label + " · " + first.Value + "，" + first.Detail + "（" + zone + "）。"
		if len(group) == 1 {
			m.Subject = first.Label + " · 周期任务提醒｜" + first.Value
		}
	}
	if more := len(group) - len(m.Rows); more > 0 {
		m.Note = fmt.Sprintf("另有 %d 项待完成，请打开清单查看全部任务。", more)
	}
	return m
}

func codesMail(d codeDrop, list []giftCode, ending bool) mailContent {
	game := findGame(d.Game).Name
	count := len(list)
	m := mailContent{
		category: "兑换码",
		Badge:    "前瞻发码", Context: game + "  /  " + d.title(),
		Heading: fmt.Sprintf("新公布 %d 条兑换码", count), Action: "查看并标记兑换码",
		Note: "复制到游戏内兑换，再回来标记进度。",
	}
	m.Subject = game + " · " + d.Version + " 前瞻｜" + m.Heading
	if ending {
		m.Badge, m.Tone = "即将截止", "urgent"
		m.Heading = fmt.Sprintf("还有 %d 条兑换码未标记", count)
		m.Subject = fmt.Sprintf("%s · %s 前瞻兑换码即将截止｜%d 条未标记", game, d.Version, count)
	}
	if d.Category != "" {
		m.Badge = d.codeTitle()
		m.Context = game + "  /  " + d.codeTitle()
		if ending {
			m.Badge += "即将截止"
		} else {
			m.Heading = fmt.Sprintf("新收录 %d 条兑换码", count)
		}
		m.Subject = game + " · " + m.Badge + "｜" + m.Heading
		m.Note = d.sourceLabel() + " · 复制到游戏内兑换，再回来标记进度。"
	}
	switch {
	case d.Category == permanent:
		m.Intro = "长期收录，实际可用性以游戏内兑换结果为准。"
	case d.Conflict:
		m.Intro = "不同来源的截止时间不一致，请以游戏内公告为准。"
	case len(d.End) == 10 && mailDate(d.End) != "":
		m.Intro = "兑换截止日期为 " + d.End + "，具体时刻待确认。"
	case mailDate(d.End) != "":
		m.Highlight = mailLine{Label: "兑换截止 · 北京时间", Value: mailDate(d.End)}
	default:
		m.Intro = "兑换截止时间尚未公布，建议尽早兑换。"
	}
	m.Preview = m.Intro
	if m.Highlight.Value != "" {
		m.Preview = "北京时间 " + m.Highlight.Value + " 截止。请在游戏内兑换。"
	}
	for _, code := range list {
		code.Reward = mailCopy(code.Reward, 90)
		m.Codes = append(m.Codes, code)
	}
	return m
}
