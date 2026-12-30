package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func blankSMTP(t *testing.T) {
	t.Helper()
	for _, key := range []string{"SMTP_HOST", "SMTP_PORT", "SMTP_USER", "SMTP_PASSWORD", "SMTP_FROM"} {
		t.Setenv(key, "")
	}
}

func sampleSMTP() smtpConfig {
	return smtpConfig{smtpFields: smtpFields{Enabled: true, Host: "mx.example.org", Port: 587, Security: "auto", User: "mailer@example.org"}, Password: " secret-value "}
}

func TestSMTPConfiguration(t *testing.T) {
	blankSMTP(t)
	a := testApp(t)
	c := sampleSMTP()
	for method, path := range map[string]string{"GET": "admin/smtp", "PUT": "admin/smtp", "POST": "admin/smtp/test"} {
		if call(a, method, path, "{}", "").Code != 401 {
			t.Fatal("unguarded SMTP endpoint", path)
		}
	}
	status := func(enabled bool) {
		for _, path := range []string{"me", "admin/status"} {
			response := call(a, "GET", path, "", a.admin)
			if response.Code != 200 || !strings.Contains(response.Body.String(), `"smtp":`+pack(enabled)) ||
				strings.Contains(response.Body.String(), c.User) || strings.Contains(response.Body.String(), "secret-value") {
				t.Fatal("unexpected SMTP status", path)
			}
		}
	}
	status(false)
	saved := call(a, "PUT", "admin/smtp", pack(c), a.admin)
	if saved.Code != 200 {
		t.Fatal(saved.Code, saved.Body.String())
	}
	for _, response := range []string{saved.Body.String(), call(a, "GET", "admin/smtp", "", a.admin).Body.String()} {
		if strings.Contains(response, "secret-value") || strings.Contains(response, `"password"`) ||
			!strings.Contains(response, `"hasPassword":true`) || !strings.Contains(response, `"revision":1`) {
			t.Fatal("SMTP secret exposed or presence flag lost")
		}
	}
	status(true)
	var ciphertext string
	if err := a.db.QueryRow("SELECT secret FROM smtp_settings").Scan(&ciphertext); err != nil ||
		strings.Contains(ciphertext, c.Password) || strings.Contains(ciphertext, c.User) {
		t.Fatal("plaintext SMTP credentials")
	}
	if call(a, "PUT", "admin/smtp", pack(c), a.admin).Code != 409 {
		t.Fatal("stale update accepted")
	}
	c.Revision++
	c.Password = ""
	c.From = "updates@example.org"
	if call(a, "PUT", "admin/smtp", pack(c), a.admin).Code != 200 {
		t.Fatal("preserve password")
	}
	var sent []string
	a.mail = func(_ context.Context, config smtpConfig, to string, msg mailMessage) error {
		if config.Password != " secret-value " || config.sender() != c.From || config.Revision != 2 {
			t.Fatal("stale credentials")
		}
		sent = append(sent, msg.Subject)
		return nil
	}
	request := func() int { return call(a, "POST", "auth/email/request", `{"email":"person@example.org"}`, "").Code }
	if request() != 200 || len(sent) != 1 || !strings.Contains(sent[0], "验证码") {
		t.Fatal("OTP did not use current SMTP")
	}
	storageExec(t, a.db, `INSERT INTO accounts(id,email,prefs) VALUES('x','person@example.org','{"email":true}')`)
	target := target{uid: "x", id: "email", data: "person@example.org"}
	ev := Event{ID: "sample", Game: "ys", Title: "风之歌与花之名", Start: "2027-01-06T10:00:00+08:00"}
	notice := notification{path: eventPath(ev.ID), email: func() mailContent { return changeMail(Event{}, ev) }}
	a.deliver(context.Background(), target, "job", notice)
	if len(sent) != 2 || !strings.Contains(sent[1], "新增日程") || !strings.Contains(sent[1], ev.Title) {
		t.Fatal("reminder did not use current SMTP")
	}
	storageExec(t, a.db, "UPDATE accounts SET prefs='{}' WHERE id='x'")
	a.deliver(t.Context(), target, "unsubscribed", notice)
	if len(sent) != 2 || sqlCount(t, a, "deliveries WHERE id='unsubscribed'") != 0 {
		t.Fatal("queued mail sent after opt-out")
	}
	storageExec(t, a.db, `UPDATE accounts SET prefs='{"email":true}' WHERE id='x'`)
	c.Revision++
	c.Enabled = false
	if call(a, "PUT", "admin/smtp", pack(c), a.admin).Code != 200 || request() != 503 {
		t.Fatal("disable did not take effect")
	}
	status(false)
	a.deliver(context.Background(), target, "paused", notice)
	if len(sent) != 2 || sqlCount(t, a, "deliveries WHERE id='paused'") != 0 {
		t.Fatal("disabled mail consumed delivery attempts")
	}

	var backup bytes.Buffer
	if err := snapshot(a.dir, &backup); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(backup.Bytes(), []byte("secret-value")) || bytes.Contains(backup.Bytes(), []byte(c.User)) {
		t.Fatal("credentials visible in snapshot")
	}
	dir := t.TempDir()
	if err := restoreSnapshot(dir, &backup); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SMTP_HOST", "other.example.com")
	b := reopenStorage(t, dir)
	restored := b.smtp.Load()
	if restored.Revision != 3 || restored.Enabled || restored.Host != c.Host || restored.Password != " secret-value " {
		t.Fatal("saved settings lost during restore")
	}
	c.Revision++
	cipher := smtpPatch{smtpConfig: c, ClearPassword: true}
	if call(b, "PUT", "admin/smtp", pack(cipher), b.admin).Code != 200 || b.smtp.Load().Password != "" {
		t.Fatal("clear failed")
	}
	storageExec(t, b.db, "UPDATE smtp_settings SET secret='corrupt'")
	b.db.Close()
	if _, err := openApp(dir, b.origin); err == nil || !strings.Contains(err.Error(), "SMTP") {
		t.Fatal("unreadable SMTP settings ignored")
	}
}

func TestSMTPDraftAndEnvironment(t *testing.T) {
	blankSMTP(t)
	t.Setenv("SMTP_HOST", "smtp.example.org")
	t.Setenv("SMTP_PORT", "465")
	t.Setenv("SMTP_USER", "sender@example.org")
	t.Setenv("SMTP_PASSWORD", "deployment-secret")
	a := testApp(t)
	original := *a.smtp.Load()
	if !original.Enabled || !original.implicitTLS() || original.Revision != 0 {
		t.Fatal("missing environment defaults")
	}
	var draft struct {
		smtpPatch
		To string `json:"to"`
	}
	draft.smtpFields = original.smtpFields
	draft.To = "recipient@example.org"
	test := func(code int) {
		t.Helper()
		w := call(a, "POST", "admin/smtp/test", pack(draft), a.admin)
		if w.Code != code || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("test status %d, want %d", w.Code, code)
		}
	}
	sent := 0
	a.mail = func(_ context.Context, c smtpConfig, to string, msg mailMessage) error {
		sent++
		if to != draft.To || !strings.Contains(msg.Subject, "测试") || !strings.Contains(msg.Text, a.origin) || !c.Enabled {
			t.Fatal("incorrect test email")
		}
		if sent == 1 && c.Password != original.Password {
			t.Fatal("saved credential not reused")
		}
		if sent > 1 && (c.Host != draft.Host || c.Password != draft.Password) {
			t.Fatal("test ignored draft")
		}
		if sent == 2 {
			return errors.New("untrusted relay echoed deployment-secret")
		}
		return nil
	}
	test(200)
	for _, change := range []func(*smtpFields){
		func(c *smtpFields) { c.Host = "new.example.org" },
		func(c *smtpFields) { c.User = "other@example.org" },
		func(c *smtpFields) { c.Port = 587 },
		func(c *smtpFields) { c.Security = "starttls" },
	} {
		draft.smtpFields = original.smtpFields
		change(&draft.smtpFields)
		test(400)
		if call(a, "PUT", "admin/smtp", pack(draft.smtpPatch), a.admin).Code != 400 {
			t.Fatal("credential retargeting permitted")
		}
	}
	draft.smtpConfig = sampleSMTP()
	draft.Enabled = false
	test(502)
	for range 3 {
		test(200)
	}
	test(429)
	if sent != 5 || *a.smtp.Load() != original || sqlCount(t, a, "smtp_settings") != 0 {
		t.Fatal("test changed live mail or bypassed rate limit")
	}
}

func TestSMTPValidation(t *testing.T) {
	blankSMTP(t)
	a := testApp(t)
	c := sampleSMTP()
	var payload map[string]any
	for key, values := range map[string][]any{
		"host": {"localhost", "127.0.0.1", "::1", "169.254.169.254", "10.0.0.5", "https://mx.example.org", "mx.example.org:587", "bad\nvalue"},
		"port": {0, 65536}, "security": {"plain"}, "from": {"bad", "a@example.org\r\nTo: b@example.org"},
		"user": {"", "name\x00x"}, "password": {"", "p\nx"}, "to": {"a@example.com,b@example.com", "a@example.org\r\nBcc: other@example.com"},
	} {
		for _, value := range values {
			if err := json.Unmarshal([]byte(pack(c)), &payload); err != nil {
				t.Fatal(err)
			}
			payload["to"] = "test@example.org"
			payload[key] = value
			if w := call(a, http.MethodPost, "admin/smtp/test", pack(payload), a.admin); w.Code != 400 {
				t.Fatalf("invalid %s accepted, http %d", key, w.Code)
			}
		}
	}
	if sqlCount(t, a, "smtp_settings") != 0 {
		t.Fatal("invalid draft saved")
	}
	storageExec(t, a.db, "CREATE TRIGGER reject BEFORE INSERT ON smtp_settings BEGIN SELECT RAISE(ABORT,'reject'); END")
	if call(a, "PUT", "admin/smtp", pack(c), a.admin).Code != 500 || a.smtp.Load().Enabled {
		t.Fatal("failed save changed live configuration")
	}
}
