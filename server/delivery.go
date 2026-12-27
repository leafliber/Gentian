package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	webpush "github.com/SherClockHolmes/webpush-go"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"slices"
	"strings"
	"time"
)

func (a *App) initVAPID() error {
	pair, e := a.secret(vapidFile, func() string {
		priv, pub, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			return ""
		}
		return priv + ":" + pub
	})
	if e != nil {
		return e
	}
	var ok bool
	a.vapidPriv, a.vapidPub, ok = strings.Cut(pair, ":")
	if !ok {
		return errors.New("invalid VAPID key file")
	}
	return nil
}
func sendMail(to, subject, body string) error {
	host := os.Getenv("SMTP_HOST")
	port := env("SMTP_PORT", "587")
	from, e := mail.ParseAddress(env("SMTP_FROM", os.Getenv("SMTP_USER")))
	if e != nil || host == "" {
		return errors.New("SMTP not configured")
	}
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	dialer := net.Dialer{Timeout: 8 * time.Second}
	conn, e := dialer.Dial("tcp", net.JoinHostPort(host, port))
	if e != nil {
		return e
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(18 * time.Second))
	if port == "465" {
		conn = tls.Client(conn, cfg)
	}
	c, e := smtp.NewClient(conn, host)
	if e != nil {
		return e
	}
	defer c.Close()
	if port != "465" {
		if e = c.StartTLS(cfg); e != nil {
			return e
		}
	}
	if user := os.Getenv("SMTP_USER"); user != "" {
		if e = c.Auth(smtp.PlainAuth("", user, os.Getenv("SMTP_PASSWORD"), host)); e != nil {
			return e
		}
	}
	if e = c.Mail(from.Address); e != nil {
		return e
	}
	if e = c.Rcpt(to); e != nil {
		return e
	}
	w, e := c.Data()
	if e != nil {
		return e
	}
	encode := base64.StdEncoding.EncodeToString
	_, e = fmt.Fprintf(w, "From: Gentian <%s>\r\nTo: <%s>\r\nDate: %s\r\nSubject: =?UTF-8?B?%s?=\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", from.Address, to, time.Now().Format(time.RFC1123Z), encode([]byte(subject)), encode([]byte(body)))
	if e != nil {
		return e
	}
	return w.Close()
}

type due struct {
	at    time.Time
	label string
}

func reminders(ev Event, r Rule, at time.Time) []due {
	if ev.Cancelled || ev.Tentative {
		return nil
	}
	var out []due
	for _, item := range []struct {
		date    string
		minutes int
		label   string
	}{{ev.Start, r.Before, "开始"}, {ev.End, r.Last, "结束"}} {
		t, err := time.Parse(time.RFC3339, item.date)
		if err != nil || item.minutes <= 0 || !at.Before(t) {
			continue
		}
		trigger := t.Add(-time.Duration(item.minutes) * time.Minute)
		if !at.Before(trigger) && at.Sub(trigger) < 10*time.Minute {
			out = append(out, due{t, item.label})
		}
	}
	return out
}
func (a *App) deliverLoop(ctx context.Context) {
	for ctx.Err() == nil {
		a.db.Exec("DELETE FROM challenges WHERE expires<=?", now())
		a.db.Exec("DELETE FROM limits WHERE expires<=?", now())
		a.db.Exec("DELETE FROM sessions WHERE expires<=?", now())
		a.db.Exec("DELETE FROM deliveries WHERE ts<?", now()-86400*15)
		a.dispatch(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

type target struct {
	uid, id, data string
	prefs         Prefs
}

const recipients = `SELECT id,'email',email,prefs FROM accounts WHERE email IS NOT NULL AND json_extract(prefs,'$.email')=1 AND id NOT IN (SELECT uid FROM paused_notifications)
 UNION ALL SELECT d.uid,d.id,d.body,a.prefs FROM devices d JOIN accounts a ON a.id=d.uid WHERE d.uid NOT IN (SELECT uid FROM paused_notifications)`

func targets(q queryer) ([]target, error) {
	rows, e := q.Query(recipients)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var all []target
	for rows.Next() {
		var t target
		var raw string
		if e = rows.Scan(&t.uid, &t.id, &t.data, &raw); e != nil {
			return nil, e
		}
		if json.Unmarshal([]byte(raw), &t.prefs) == nil {
			all = append(all, t)
		}
	}
	return all, rows.Err()
}
func (a *App) dispatch(ctx context.Context) {
	all, e := targets(a.db)
	if e != nil {
		return
	}
	a.dispatchChanges(ctx, all)
	events, e := a.allEvents()
	if e != nil {
		return
	}
	for _, t := range all {
		for _, ev := range events {
			if ctx.Err() != nil {
				return
			}
			rule, ok := t.prefs.match(ev)
			if !ok || t.prefs.completed(ev) {
				continue
			}
			for _, d := range reminders(ev, rule, time.Now()) {
				a.send(ctx, t, ev, d)
			}
		}
	}
}
func (a *App) send(ctx context.Context, t target, ev Event, d due) {
	var rev int
	var raw string
	var prefs Prefs
	if a.db.QueryRow(`SELECT sequence FROM events WHERE id=? AND NOT EXISTS(
      SELECT 1 FROM doc_revisions v WHERE v.doc=events.doc AND rev>1 AND settled=0 AND rev=(SELECT max(rev) FROM doc_revisions WHERE doc=events.doc))`, ev.ID).Scan(&rev) != nil || rev != ev.Sequence {
		return
	}
	if a.db.QueryRow("SELECT prefs FROM accounts WHERE id=? AND id NOT IN (SELECT uid FROM paused_notifications)", t.uid).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &prefs) != nil {
		return
	}
	if r, ok := prefs.match(ev); !ok || prefs.completed(ev) || !slices.Contains(reminders(ev, r, time.Now()), d) {
		return
	}
	deliveryKey := func(id string) string {
		return digest(strings.Join([]string{t.uid, t.id, id, d.label, utc(d.at)}, "/"))
	}
	for _, id := range ev.Aliases {
		var sent bool
		if a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM deliveries WHERE id=? AND done=1)", deliveryKey(id)).Scan(&sent) != nil || sent {
			return
		}
	}
	key := deliveryKey(ev.ID)
	title := findGame(ev.Game).Name + " · " + ev.Title
	body := d.at.In(cn).Format("01 月 02 日 15:04") + " " + d.label + "（北京时间）"
	a.deliver(ctx, t, ev, key, "游戏日程提醒", title, body)
}
func (a *App) deliver(ctx context.Context, t target, ev Event, key, subject, title, body string) {
	res, e := a.db.Exec(`INSERT INTO deliveries VALUES(?,?,?,?,1,?,0) ON CONFLICT(id) DO UPDATE SET attempts=attempts+1,retry=excluded.retry WHERE done=0 AND retry<=? AND attempts<3`, key, t.uid, t.id, now(), now()+90, now())
	if e != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	url := a.origin + "/?event=" + ev.ID
	if t.id == "email" {
		var email string
		if a.db.QueryRow("SELECT email FROM accounts WHERE id=?", t.uid).Scan(&email) != nil || email != t.data {
			return
		}
		e = a.mail(email, "Gentian · "+subject, title+"\n"+body+"\n"+url+"\n\n管理订阅或关闭邮件提醒 "+a.origin+"/subscriptions")
	} else {
		var current string
		var sub webpush.Subscription
		if a.db.QueryRow("SELECT body FROM devices WHERE id=? AND uid=?", t.id, t.uid).Scan(&current) != nil || current != t.data {
			return
		}
		raw, e1 := a.unseal(t.data)
		if e1 != nil || json.Unmarshal([]byte(raw), &sub) != nil {
			return
		}
		result, err := webpush.SendNotificationWithContext(ctx, []byte(pack(map[string]string{"title": title, "body": body, "url": url, "tag": key})), &sub, &webpush.Options{
			TTL: 300, HTTPClient: a.client, Subscriber: env("VAPID_CONTACT", a.origin), VAPIDPrivateKey: a.vapidPriv, VAPIDPublicKey: a.vapidPub,
		})
		if err != nil {
			return
		}
		result.Body.Close()
		if result.StatusCode == 404 || result.StatusCode == 410 {
			a.db.Exec("DELETE FROM devices WHERE id=?", t.id)
		}
		if result.StatusCode/100 != 2 {
			return
		}
	}
	if e == nil {
		a.db.Exec("UPDATE deliveries SET done=1 WHERE id=?", key)
	}
}
