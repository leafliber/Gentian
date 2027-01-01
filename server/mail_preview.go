package main

import (
	"encoding/base64"
	"net/http"
	"strings"
	"time"
)

type mailSample struct {
	Name string `json:"name"`
	mailMessage
}

// Use fixed fixtures. This route neither reads account data nor sends mail.
// Render the same templates as SMTP, inlining the CID resource for the browser.
func mailSamples(origin string) ([]mailSample, error) {
	start := time.Date(2027, 1, 6, 10, 0, 0, 0, cn)
	end := start.AddDate(0, 0, 12).Add(2 * time.Hour)
	ev := Event{ID: "sample", Game: "ys", Kind: "event", Title: "风之歌与花之名", Brief: "完成限时挑战，收集庆典花券，前往活动商店兑换奖励。", Start: start.Format(time.RFC3339), End: end.Format(time.RFC3339)}
	closing := start.Add(time.Hour)
	banner := Event{ID: "sample", Game: "ak", Kind: "banner", Title: "现实之上六百米 · 复刻寻访", End: closing.Format(time.RFC3339)}
	live := Event{ID: "sample", Game: "zzz", Kind: "live", Title: "新版本前瞻特别节目"}
	version := Event{ID: "sample", Game: "sr", Kind: "version", Title: "新版本更新维护"}
	old, cancelled, pending := ev, ev, ev
	old.End = end.AddDate(0, 0, 2).Format(time.RFC3339)
	cancelled.Cancelled, pending.Tentative = true, true
	tasks := []occurrence{
		{Game: "ys", Title: "每日委托", End: start.Add(18 * time.Hour).Unix()},
		{Game: "sr", Title: "每日实训", End: start.Add(18 * time.Hour).Unix()},
		{Game: "ak", Title: "每周任务", End: start.AddDate(0, 0, 5).Add(-6 * time.Hour).Unix()},
	}
	drop := codeDrop{Game: "ww", Version: "3.2", End: start.Add(14 * time.Hour).Format(time.RFC3339)}
	codes := []giftCode{{Value: "DEMO7TIDE01A", Reward: "星声 × 100"}, {Value: "DEMO7TIDE02B", Reward: "星声 × 100、贝币 × 20,000"}}
	event := eventPath("sample")
	digest := digestMail([]mailSection{
		{scheduleMail(banner, due{closing, "结束"}), eventPath("sample-banner")},
		{changeMail(old, ev), event},
		{codesMail(drop, codes, false), eventPath("sample-codes")},
		{tasksMail(tasks, routineSettings{}), "/subscriptions/tasks"},
	})
	samples := []struct {
		name, path string
		m          mailContent
	}{
		{"订阅汇总", "", digest},
		{"活动截止", event, scheduleMail(banner, due{closing, "结束"})},
		{"活动开始", event, scheduleMail(ev, due{start, "开始"})},
		{"前瞻开播", event, scheduleMail(live, due{start.Add(9*time.Hour + 30*time.Minute), "开始"})},
		{"版本更新", event, scheduleMail(version, due{start.Add(-4 * time.Hour), "开始"})},
		{"日程改期", event, changeMail(old, ev)},
		{"新增日程", event, changeMail(Event{}, ev)},
		{"日程取消", event, changeMail(ev, cancelled)},
		{"日程恢复", event, changeMail(cancelled, ev)},
		{"时间撤回", event, changeMail(ev, pending)},
		{"时间确认", event, changeMail(pending, ev)},
		{"周期任务", "/subscriptions/tasks", tasksMail(tasks, routineSettings{})},
		{"前瞻发码", event, codesMail(drop, codes, false)},
		{"兑换码截止", event, codesMail(drop, codes[:1], true)},
		{"登录验证码", "", verificationMail("086215", false)},
		{"绑定邮箱", "", verificationMail("748092", true)},
		{"邮件服务测试", "", testMail(origin, false, start)},
	}
	logo := "data:image/png;base64," + base64.StdEncoding.EncodeToString(mailMark)
	out := make([]mailSample, 0, len(samples))
	for _, sample := range samples {
		msg, err := sample.m.render(origin, sample.path)
		if err != nil {
			return nil, err
		}
		msg.HTML = strings.Replace(msg.HTML, "cid:gentian-mark@assets.gentian", logo, 1)
		msg.HTML = strings.ReplaceAll(msg.HTML, ` href="`, ` data-href="`)
		out = append(out, mailSample{sample.name, msg})
	}
	return out, nil
}

func (a *App) previewMail(w http.ResponseWriter, _ *http.Request) {
	samples, err := mailSamples(a.origin)
	if !internal(w, err) {
		respond(w, samples)
	}
}
