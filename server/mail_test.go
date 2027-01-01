package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

const mailOrigin = "https://games.example.org"

func rendered(t *testing.T, content mailContent, path string) mailMessage {
	t.Helper()
	msg, err := content.render(mailOrigin, path)
	if err != nil || strings.Contains(msg.HTML, "ZgotmplZ") {
		t.Fatal("mail rendering failed", err)
	}
	return msg
}

func TestMailWireFormat(t *testing.T) {
	at := time.Date(2027, 1, 11, 23, 0, 0, 0, time.UTC)
	ev := Event{Game: "ys", Kind: "event", Title: "风之歌 <img src=x>\r\nBcc: fake@example.org " + strings.Repeat("限时活动", 15), Brief: "<a href='evil'>奖励 & 其他</a>"}
	msg := rendered(t, scheduleMail(ev, due{at, "结束"}), eventPath("ys-1"))
	raw := encodeMail("sender@example.org", "fan@example.org", msg)
	if bytes.Contains(bytes.ReplaceAll(raw, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatal("bare newline")
	}
	env, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(env.Header.Get("Subject"))
	if err != nil || subject != msg.Subject || env.Header.Get("Bcc") != "" || env.Header.Get("Message-ID") == "" {
		t.Fatal("invalid headers", subject, err)
	}
	reader := func(header string, in io.Reader, want string) *multipart.Reader {
		t.Helper()
		kind, params, e := mime.ParseMediaType(header)
		if e != nil || kind != want || params["boundary"] == "" {
			t.Fatal(header, e)
		}
		return multipart.NewReader(in, params["boundary"])
	}
	next := func(src *multipart.Reader) *multipart.Part {
		t.Helper()
		p, e := src.NextPart()
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	decode := func(p *multipart.Part, want string) string {
		t.Helper()
		kind, params, e := mime.ParseMediaType(p.Header.Get("Content-Type"))
		if e != nil || kind != want || p.Header.Get("Content-Transfer-Encoding") != "base64" || strings.HasPrefix(kind, "text/") && params["charset"] != "UTF-8" {
			t.Fatal(kind, params, e)
		}
		body, e := io.ReadAll(p)
		if e != nil {
			t.Fatal(e)
		}
		for _, line := range bytes.Split(body, []byte("\r\n")) {
			if len(line) > 76 {
				t.Fatal("unwrapped MIME part")
			}
		}
		decoded, e := base64.StdEncoding.DecodeString(string(body))
		if e != nil {
			t.Fatal(e)
		}
		return string(decoded)
	}
	alt := reader(env.Header.Get("Content-Type"), env.Body, "multipart/alternative")
	text := decode(next(alt), "text/plain")
	group := next(alt)
	related := reader(group.Header.Get("Content-Type"), group, "multipart/related")
	html := decode(next(related), "text/html")
	logo := next(related)
	id := strings.Trim(logo.Header.Get("Content-ID"), "<>")
	if id == "" || !strings.Contains(html, "cid:"+id) || logo.Header.Get("Content-Disposition") != "inline" || decode(logo, "image/png") != string(mailMark) {
		t.Fatal("broken inline mark")
	}
	for _, src := range []*multipart.Reader{related, alt} {
		if _, e := src.NextPart(); e != io.EOF {
			t.Fatal("unexpected MIME part or incomplete boundaries", e)
		}
	}
	if strings.ReplaceAll(text, "\r\n", "\n") != msg.Text || strings.ReplaceAll(html, "\r\n", "\n") != msg.HTML || strings.Contains(html, "<img src=x>") || strings.Contains(html, "<a href='evil'") || strings.Count(html, "<img") != 1 {
		t.Fatal("body changed in transit or markup was not escaped")
	}
	for _, value := range []string{"2027-01-12 07:00", "北京时间", mailOrigin + "/?event=ys-1", mailOrigin + "/subscriptions", "标记完成"} {
		if !strings.Contains(html, value) || !strings.Contains(text, value) {
			t.Fatal("missing in one representation", value)
		}
	}
}

func TestMailPrivacyAndPreview(t *testing.T) {
	for _, bind := range []bool{true, false} {
		m := rendered(t, verificationMail("000012", bind), "")
		if strings.Contains(m.Subject+m.Preview, "000012") || strings.Contains(m.Subject, "绑定") != bind {
			t.Fatal("wrong purpose or sensitive preview")
		}
		for _, body := range []string{m.Text, m.HTML} {
			if strings.Count(body, "000012") != 1 || !strings.Contains(body, "5 分钟") || strings.Contains(body, "/subscriptions") || strings.Contains(body, "href=") {
				t.Fatal("invalid verification body")
			}
		}
	}
	a := testApp(t)
	c := sampleSMTP()
	a.smtp.Store(&c)
	a.mail = func(context.Context, smtpConfig, string, mailMessage) error { t.Fatal("preview sent mail"); return nil }
	if res := call(a, "GET", "admin/smtp/preview", "", ""); res.Code != 401 {
		t.Fatal(res.Code)
	}
	res := call(a, "GET", "admin/smtp/preview", "", a.admin)
	var samples []mailSample
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &samples) != nil || len(samples) != 17 {
		t.Fatal("missing samples", res.Code, len(samples))
	}
	for _, secret := range []string{c.User, c.Password, c.Host, a.admin} {
		if strings.Contains(res.Body.String(), secret) {
			t.Fatal("private settings in preview")
		}
	}
	names := map[string]bool{}
	for _, s := range samples {
		if s.Name == "" || names[s.Name] || s.Subject == "" || s.Preview == "" || s.Text == "" || !strings.Contains(s.HTML, "data:image/png;base64,") || strings.Contains(s.HTML, " href=") || strings.Contains(s.HTML, "ZgotmplZ") {
			t.Fatal("invalid sample", s.Name)
		}
		names[s.Name] = true
	}
	if !names["订阅汇总"] {
		t.Fatal("missing digest preview")
	}
}

func TestMailContentByPurpose(t *testing.T) {
	at := time.Date(2027, 1, 3, 12, 0, 0, 0, cn)
	ev := Event{ID: "sr-1", Game: "sr", Kind: "event", Title: "旅途", Start: "2027-01-01T05:00:00Z", End: "2027-01-03T04:00:00Z"}
	check := func(content mailContent, want ...string) mailMessage {
		t.Helper()
		m := rendered(t, content, eventPath(ev.ID))
		for _, w := range want {
			if !strings.Contains(m.Text, w) || !strings.Contains(m.HTML, w) {
				t.Fatalf("missing %q in %s", w, m.Subject)
			}
		}
		return m
	}
	for kind, label := range map[string]string{"event": "开始", "version": "更新", "live": "开播", "banner": "开始"} {
		v := ev
		v.Kind = kind
		check(scheduleMail(v, due{at, "开始"}), "即将"+label, "2027-01-03 12:00")
	}
	earlier := ev
	earlier.End = "2027-01-02T23:00:00+08:00"
	check(changeMail(ev, earlier), "提前", "2027-01-03 12:00", "2027-01-02 23:00")
	check(changeMail(earlier, ev), "延后")
	cancel := ev
	cancel.Cancelled = true
	check(changeMail(ev, cancel), "日程取消", "已取消", "原安排")
	check(changeMail(cancel, ev), "日程恢复", "2027-01-01 13:00")
	pending := ev
	pending.Tentative = true
	check(changeMail(ev, pending), "待确认", "原时间已撤回")
	check(changeMail(pending, ev), "时间已确认")
	check(changeMail(Event{}, ev), "新增日程", "2027-01-01 13:00", "2027-01-03 12:00")
	codes := []giftCode{{Value: "DEMO1234", Reward: "星声 × 100"}}
	d := codeDrop{Game: "ww", Version: "3.2", End: "2027-01-03"}
	m := check(codesMail(d, codes, false), "DEMO1234", "星声 × 100", "具体时刻待确认")
	if strings.Contains(m.Text, "00:00") {
		t.Fatal("invented expiration")
	}
	d.End = "2027-01-03T04:00:00Z"
	m = check(codesMail(d, codes, true), "未标记", "2027-01-03 12:00")
	if !strings.Contains(m.Subject, "即将截止") || strings.Contains(m.Subject+m.Preview, codes[0].Value) {
		t.Fatal("wrong expiration subject or preview")
	}
	d.Conflict = true
	m = check(codesMail(d, codes, false), "不一致")
	if strings.Contains(m.Text, "2027-01-03") {
		t.Fatal("conflicting end presented as confirmed")
	}
	group := []occurrence{{Game: "sr", Title: "每日实训", End: at.Unix()}}
	check(tasksMail(group, routineSettings{Zone: "America/Los_Angeles"}), "America/Los_Angeles", "01/02 20:00", "每日实训")
	for range 13 {
		group = append(group, group[0])
	}
	m = rendered(t, tasksMail(group, routineSettings{}), "/subscriptions/tasks")
	for _, body := range []string{m.Text, m.HTML} {
		if !strings.Contains(body, "14 项") || !strings.Contains(body, "另有 2 项") || !strings.Contains(body, mailOrigin+"/subscriptions/tasks") {
			t.Fatal("task overflow missing count or link")
		}
	}
}

func TestMailDigestDetails(t *testing.T) {
	at := time.Date(2027, 1, 3, 12, 0, 0, 0, cn)
	first := Event{Game: "ys", Kind: "event", Title: "春日挑战 <img src=x>", End: at.Format(time.RFC3339)}
	second := Event{Game: "ak", Kind: "banner", Title: "复刻寻访"}
	build := func() []mailSection {
		return []mailSection{
			{scheduleMail(second, due{at.Add(-time.Minute), "开始"}), eventPath("second")},
			{scheduleMail(first, due{at, "结束"}), eventPath("first")},
		}
	}
	m := rendered(t, digestMail(build()), "")
	if !strings.Contains(m.Subject, "1 条即将截止 · 1 条即将开始") ||
		!strings.HasPrefix(m.Preview, "即将截止") || strings.Count(m.HTML, "<img") != 1 ||
		strings.Count(m.HTML, "href=") != 3 || strings.Count(m.HTML, "cid:") != 1 {
		t.Fatal("wrong summary, unsafe title or repeated layout", m.Subject, m.Preview)
	}
	tasks := tasksMail([]occurrence{{Game: "sr", Title: "每日实训", End: at.Unix()}}, routineSettings{Zone: "America/Los_Angeles"})
	m = rendered(t, digestMail(append(build(), mailSection{tasks, "/subscriptions/tasks"})), "")
	for _, body := range []string{m.Text, m.HTML} {
		for _, part := range []string{"北京时间", "2027-01-03 12:00", "America/Los_Angeles", "01/02 20:00",
			mailOrigin + eventPath("first"), mailOrigin + eventPath("second"), mailOrigin + "/subscriptions/tasks"} {
			if !strings.Contains(body, part) {
				t.Fatal("missing digest detail", part)
			}
		}
	}
}
