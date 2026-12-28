package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// SMTP replies can contain addresses, credentials or arbitrary relay text.
// Only report the stage at which delivery failed.
type smtpError string

func (e smtpError) Error() string { return string(e) }

func sendSMTP(ctx context.Context, c smtpConfig, to, subject, body string) error {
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
	return smtpExchange(conn, cfg, c, to, subject, body)
}

func smtpExchange(conn net.Conn, cfg *tls.Config, c smtpConfig, to, subject, body string) error {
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
	encode := base64.StdEncoding.EncodeToString
	var data strings.Builder
	fmt.Fprintf(&data, "From: Gentian <%s>\r\nTo: <%s>\r\nDate: %s\r\nSubject: =?UTF-8?B?%s?=\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", from, to, time.Now().Format(time.RFC1123Z), encode([]byte(subject)))
	payload := encode([]byte(body))
	for len(payload) > 0 {
		n := min(76, len(payload))
		data.WriteString(payload[:n] + "\r\n")
		payload = payload[n:]
	}
	if _, err = w.Write([]byte(data.String())); err != nil || w.Close() != nil {
		return smtpError("邮件提交失败，请检查网络和服务商的发送限制")
	}
	// The relay accepted DATA. A failed QUIT should not trigger another delivery.
	client.Quit()
	return nil
}
