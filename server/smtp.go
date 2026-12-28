package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Only these fields and hasPassword are returned to the admin browser.
type smtpFields struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	User     string `json:"user"`
	From     string `json:"from"`
	Revision int    `json:"revision"`
}

type smtpConfig struct {
	smtpFields
	Password string `json:"password"`
}

type smtpPatch struct {
	smtpConfig
	ClearPassword bool `json:"clearPassword"`
}

func (c smtpConfig) respond(w http.ResponseWriter) {
	respond(w, struct {
		smtpFields
		HasPassword bool `json:"hasPassword"`
	}{c.smtpFields, c.Password != ""})
}

func envSMTP() smtpConfig {
	host := strings.ToLower(strings.TrimSpace(os.Getenv("SMTP_HOST")))
	port, _ := strconv.Atoi(env("SMTP_PORT", "587"))
	from := os.Getenv("SMTP_FROM")
	if addr, err := mail.ParseAddress(from); err == nil {
		from = addr.Address
	}
	return smtpConfig{smtpFields: smtpFields{
		Enabled: host != "", Host: host, Port: port, Security: "auto",
		User: os.Getenv("SMTP_USER"), From: from,
	}, Password: os.Getenv("SMTP_PASSWORD")}
}

func (a *App) loadSMTP(tx *sql.Tx) (smtpConfig, error) {
	var c smtpConfig
	var encrypted string
	err := tx.QueryRow("SELECT secret FROM smtp_settings WHERE id=1").Scan(&encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return envSMTP(), nil
	}
	if err != nil {
		return c, err
	}
	raw, err := a.unseal(encrypted)
	if err != nil || json.Unmarshal([]byte(raw), &c) != nil || c.Revision < 1 {
		return c, errors.New("cannot decrypt SMTP settings, restore the matching master-key and database")
	}
	return c, nil
}

func (c smtpFields) sender() string {
	if c.From == "" {
		return c.User
	}
	return c.From
}

func (c smtpFields) implicitTLS() bool {
	return c.Security == "tls" || c.Security == "auto" && c.Port == 465
}

// Only an operator-defined relay (exact host and port) may use private IPs.
func (c smtpFields) deploymentRelay() bool {
	port, _ := strconv.Atoi(env("SMTP_PORT", "587"))
	return c.Host != "" && strings.EqualFold(c.Host, strings.TrimSpace(os.Getenv("SMTP_HOST"))) && c.Port == port
}

var smtpLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (c smtpFields) validHost() bool {
	if c.Host == "" || len(c.Host) > 253 {
		return false
	}
	if ip, err := netip.ParseAddr(c.Host); err == nil {
		return ip.Zone() == "" && (publicIP(ip) || c.deploymentRelay())
	}
	for _, label := range strings.Split(c.Host, ".") {
		if !smtpLabel.MatchString(label) {
			return false
		}
	}
	return c.deploymentRelay() || strings.Contains(c.Host, ".") && !strings.HasSuffix(c.Host, ".localhost")
}

func validMailbox(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && len(s) <= 254 && !strings.ContainsAny(s, "\r\n") && addr.Address == s
}

func (a *App) smtpCandidate(w http.ResponseWriter, p smtpPatch) (smtpConfig, bool) {
	old := a.smtp.Load()
	c := p.smtpConfig
	if c.Revision != old.Revision {
		fail(w, 409, "邮件配置已更新，请重新加载后再试")
		return c, false
	}
	c.Host = strings.ToLower(strings.TrimSpace(c.Host))
	c.From = strings.TrimSpace(c.From)
	c.User = strings.TrimSpace(c.User)
	if c.Security == "" {
		c.Security = "auto"
	}
	invalid := func(msg string) (smtpConfig, bool) {
		fail(w, 400, msg)
		return c, false
	}
	if c.Port < 1 || c.Port > 65535 || (c.Enabled || c.Host != "") && !c.validHost() {
		return invalid("请填写有效的 SMTP 服务器域名和端口号（1–65535）")
	}
	if c.Security != "auto" && c.Security != "tls" && c.Security != "starttls" {
		return invalid("请选择自动、TLS 或 STARTTLS 加密")
	}
	if len(c.User) > 512 || len(c.Password) > 4096 || strings.ContainsAny(c.User+c.Password, "\r\n\x00") {
		return invalid("SMTP 用户名或密码格式无效")
	}
	if p.ClearPassword && c.Password != "" {
		return invalid("不能同时更新和清除密码")
	}
	if !p.ClearPassword && c.Password == "" && old.Password != "" {
		if c.Host != old.Host || c.Port != old.Port || c.implicitTLS() != old.implicitTLS() || c.User != old.User {
			return invalid("更换服务器、端口、加密方式或用户名后，请重新输入密码或明确清除密码")
		}
		c.Password = old.Password
	}
	if c.Password != "" && c.User == "" || c.Enabled && c.User != "" && c.Password == "" {
		return invalid("请同时填写 SMTP 用户名和密码，免认证时两项均留空")
	}
	if (c.Enabled || c.From != "") && !validMailbox(c.sender()) {
		return invalid("请填写有效的发件邮箱，或使用邮箱地址作为用户名")
	}
	return c, true
}

func (a *App) getSMTP(w http.ResponseWriter, _ *http.Request) {
	a.smtp.Load().respond(w)
}

func (a *App) saveSMTP(w http.ResponseWriter, r *http.Request) {
	var p smtpPatch
	if !read(w, r, &p) {
		return
	}
	a.configMu.Lock()
	defer a.configMu.Unlock()
	c, ok := a.smtpCandidate(w, p)
	if !ok {
		return
	}
	c.Revision++
	_, err := a.db.Exec("INSERT OR REPLACE INTO smtp_settings(id,secret) VALUES(1,?)", a.seal(pack(c)))
	if internal(w, err) {
		return
	}
	// Publish one immutable snapshot only after SQLite commits it.
	a.smtp.Store(&c)
	c.respond(w)
}

func (a *App) testSMTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		smtpPatch
		To string `json:"to"`
	}
	if !read(w, r, &req) {
		return
	}
	req.To = strings.TrimSpace(req.To)
	if !validMailbox(req.To) {
		fail(w, 400, "请填写一个有效的测试收件邮箱")
		return
	}
	// A disabled service can still be tried before enabling it for users.
	req.Enabled = true
	c, ok := a.smtpCandidate(w, req.smtpPatch)
	if !ok {
		return
	}
	if !a.limit("admin-smtp-test", 5, 60) {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "每分钟最多发送 5 封测试邮件，请稍后再试")
		return
	}
	err := a.mail(r.Context(), c, req.To, "Gentian · 邮件服务测试",
		"这是一封来自 "+a.origin+" 的测试邮件。收到此邮件说明本次 SMTP 测试成功。测试不会更改订阅或保存配置。")
	if err != nil {
		msg := "测试邮件发送失败，请检查 SMTP 配置"
		var safe smtpError
		if errors.As(err, &safe) {
			msg = string(safe)
		}
		fail(w, 502, msg)
		return
	}
	respond(w, true)
}
