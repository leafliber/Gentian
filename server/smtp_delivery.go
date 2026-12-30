package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// SMTP replies can contain addresses, credentials or arbitrary relay text.
// Only report the stage at which delivery failed.
type smtpError string

func (e smtpError) Error() string { return string(e) }

func sendSMTP(ctx context.Context, c smtpConfig, to string, msg mailMessage) error {
	if !c.Enabled || c.Host == "" || !validMailbox(c.sender()) || !validMailbox(to) {
		return smtpError("请检查 SMTP 配置和邮件地址")
	}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	dial := dialPublic
	if c.deploymentRelay() {
		dial = (&net.Dialer{}).DialContext
	}
	connect, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	conn, err := dial(connect, "tcp", addr)
	if err != nil {
		return smtpError("无法连接 SMTP 服务器，请检查域名、端口和出站网络")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(18 * time.Second))
	cfg := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	return smtpExchange(conn, cfg, c, to, msg)
}

func smtpExchange(conn net.Conn, cfg *tls.Config, c smtpConfig, to string, msg mailMessage) error {
	if c.implicitTLS() {
		secure := tls.Client(conn, cfg)
		if err := secure.Handshake(); err != nil {
			return smtpError("TLS 握手失败，请检查端口、加密方式和服务器证书")
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return smtpError("SMTP 服务器未正常响应，请核对端口和加密方式")
	}
	defer client.Close()
	if !c.implicitTLS() {
		if err = client.StartTLS(cfg); err != nil {
			return smtpError("STARTTLS 升级失败，请检查加密方式和服务器证书")
		}
	}
	if c.User != "" {
		if err = client.Auth(smtp.PlainAuth("", c.User, c.Password, c.Host)); err != nil {
			return smtpError("SMTP 认证失败，请检查用户名、密码或授权码及服务器认证方式")
		}
	}
	from := c.sender()
	if err = client.Mail(from); err != nil {
		return smtpError("SMTP 服务器拒绝发件地址，请检查发件权限")
	}
	if err = client.Rcpt(to); err != nil {
		return smtpError("SMTP 服务器拒绝收件地址，请检查收件邮箱")
	}
	w, err := client.Data()
	if err != nil {
		return smtpError("SMTP 服务器拒绝接收邮件正文")
	}
	if _, err = w.Write(encodeMail(from, to, msg)); err != nil || w.Close() != nil {
		return smtpError("邮件提交失败，请检查网络和服务商的发送限制")
	}
	// The relay accepted DATA. A failed QUIT should not trigger another delivery.
	client.Quit()
	return nil
}

// The HTML alternative owns its inline icon. Text-only readers get the first
// part directly, including action URLs. No request is made to fetch artwork.
func encodeMail(from, to string, msg mailMessage) []byte {
	var buf bytes.Buffer
	alternatives := multipart.NewWriter(&buf)
	subject := mime.BEncoding.Encode("UTF-8", mailCopy(msg.Subject, 72))
	subject = strings.ReplaceAll(subject, "?= =?", "?=\r\n =?")
	fmt.Fprintf(&buf, "From: Gentian <%s>\r\nTo: <%s>\r\nDate: %s\r\n", from, to, time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&buf, "Message-ID: <%x@%s>\r\nSubject: %s\r\n", random(16), from[strings.LastIndexByte(from, '@')+1:], subject)
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\nContent-Type: multipart/alternative;\r\n boundary=\"%s\"\r\n\r\n", alternatives.Boundary())

	// All MIME writes below target a bytes.Buffer. Explicitly wrap base64
	// so HTML layout and long, unbroken codes never become long SMTP lines.
	part := func(m *multipart.Writer, contentType string, data []byte) {
		h := textproto.MIMEHeader{}
		h.Set("Content-Type", contentType)
		h.Set("Content-Transfer-Encoding", "base64")
		if contentType == "image/png" {
			h.Set("Content-ID", "<gentian-mark@assets.gentian>")
			h.Set("Content-Disposition", "inline")
		}
		w, _ := m.CreatePart(h)
		payload := base64.StdEncoding.EncodeToString(data)
		for len(payload) > 76 {
			fmt.Fprint(w, payload[:76], "\r\n")
			payload = payload[76:]
		}
		fmt.Fprint(w, payload)
	}
	canonical := func(s string) []byte {
		return []byte(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n"))
	}
	part(alternatives, "text/plain; charset=UTF-8", canonical(msg.Text))
	boundary := token()
	htmlPart, _ := alternatives.CreatePart(textproto.MIMEHeader{"Content-Type": {`multipart/related; type="text/html"; boundary="` + boundary + `"`}})
	related := multipart.NewWriter(htmlPart)
	// token returns 43 URL-safe characters, a valid MIME boundary.
	related.SetBoundary(boundary)
	part(related, "text/html; charset=UTF-8", canonical(msg.HTML))
	part(related, "image/png", mailMark)
	related.Close()
	alternatives.Close()
	return buf.Bytes()
}
