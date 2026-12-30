package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"math/big"
	"mime"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// All SMTP traffic stays on a pipe. Use a throwaway certificate trusted only
// by this test so both TLS modes perform real verification and AUTH PLAIN.
func TestSMTPExchange(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	for _, mode := range []string{"starttls", "tls"} {
		t.Run(mode, func(t *testing.T) {
			c := sampleSMTP()
			c.Host = "example.com"
			c.Security = mode
			msg := rendered(t, testMail(mailOrigin, c.implicitTLS(), time.Now()), "")
			client, server := net.Pipe()
			defer client.Close()
			client.SetDeadline(time.Now().Add(5 * time.Second))
			server.SetDeadline(time.Now().Add(5 * time.Second))
			done := make(chan error, 1)
			go func() {
				defer server.Close()
				done <- receiveTestSMTP(server, cfg, c, msg)
			}()
			err := smtpExchange(client, &tls.Config{ServerName: c.Host, RootCAs: roots}, c, "test@example.org", msg)
			client.Close()
			if got := <-done; got != nil || err != nil {
				t.Fatalf("SMTP client: %v, server: %v", err, got)
			}
		})
	}
}

func receiveTestSMTP(conn net.Conn, cfg *tls.Config, c smtpConfig, want mailMessage) error {
	if c.implicitTLS() {
		conn = tls.Server(conn, cfg)
	}
	s := textproto.NewConn(conn)
	step := func(reply, command string) error {
		if err := s.PrintfLine("%s", reply); err != nil {
			return err
		}
		line, err := s.ReadLine()
		if err != nil {
			return err
		}
		if line != command {
			return errors.New("unexpected SMTP command")
		}
		return nil
	}
	const hello = "EHLO localhost"
	if err := step("220 ready", hello); err != nil {
		return err
	}
	if !c.implicitTLS() {
		if err := step("250-test\r\n250 STARTTLS", "STARTTLS"); err != nil {
			return err
		}
		if err := s.PrintfLine("220 ready"); err != nil {
			return err
		}
		s = textproto.NewConn(tls.Server(conn, cfg))
		if line, err := s.ReadLine(); err != nil || line != hello {
			return errors.New("missing post-STARTTLS greeting")
		}
	}
	auth := base64.StdEncoding.EncodeToString([]byte("\x00" + c.User + "\x00" + c.Password))
	if err := step("250-test\r\n250 AUTH PLAIN", "AUTH PLAIN "+auth); err != nil {
		return err
	}
	if err := step("235 accepted", "MAIL FROM:<"+c.sender()+">"); err != nil {
		return err
	}
	if err := step("250 accepted", "RCPT TO:<test@example.org>"); err != nil {
		return err
	}
	if err := step("250 accepted", "DATA"); err != nil {
		return err
	}
	if err := s.PrintfLine("354 continue"); err != nil {
		return err
	}
	lines, err := s.ReadDotLines()
	if err != nil {
		return err
	}
	msg := strings.Join(lines, "\n")
	env, err := mail.ReadMessage(strings.NewReader(msg))
	if err != nil {
		return err
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(env.Header.Get("Subject"))
	if err != nil || subject != want.Subject || strings.Contains(msg+want.Text+want.HTML, c.Password) {
		return errors.New("unexpected MIME message")
	}
	for _, body := range []string{want.Text, want.HTML} {
		payload := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(body, "\n", "\r\n")))
		if !strings.Contains(strings.Join(lines, ""), payload) {
			return errors.New("SMTP body did not survive transmission")
		}
	}
	if err := step("250 queued", "QUIT"); err != nil {
		return err
	}
	return s.PrintfLine("221 bye")
}
