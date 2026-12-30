package main

import (
	"context"
	"encoding/json"
	"errors"
	webpush "github.com/SherClockHolmes/webpush-go"
	"net/url"
	"slices"
	"strings"
	"sync"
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

type due struct {
	at    time.Time
	label string
}

var startOffsets = []int{0, 15, 60}
var endOffsets = []int{0, 60, 1440}

func dueAt(boundary time.Time, minutes int, at time.Time) bool {
	if minutes <= 0 || !at.Before(boundary) {
		return false
	}
	elapsed := at.Sub(boundary.Add(-time.Duration(minutes) * time.Minute))
	return elapsed >= 0 && elapsed < 10*time.Minute
}

// Rule validation and the dispatch prefilter must cover the same offsets.
// Parse each edge once before considering subscribers.
func mayRemind(ev Event, at time.Time) bool {
	if ev.Cancelled || ev.Tentative || ev.Kind == "code" {
		return false
	}
	check := func(raw string, offsets []int) bool {
		t, err := time.Parse(time.RFC3339, raw)
		return err == nil && slices.ContainsFunc(offsets, func(n int) bool { return dueAt(t, n, at) })
	}
	return check(ev.Start, startOffsets) || check(ev.End, endOffsets)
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
		if t, err := time.Parse(time.RFC3339, item.date); err == nil && dueAt(t, item.minutes, at) {
			out = append(out, due{t, item.label})
		}
	}
	return out
}

func (a *App) deliverLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	a.runDeliveries(ctx, ticker.C)
}

func (a *App) runDeliveries(ctx context.Context, ticks <-chan time.Time) {
	var workers sync.WaitGroup
	mail := startDeliveryQueue(ctx, &workers, 1)
	push := startDeliveryQueue(ctx, &workers, 4)
	defer workers.Wait()
	enqueue := func(t target, key string, send func()) {
		// Avoid filling bounded queues with reminders already handled on
		// earlier sweeps. The atomic claim in deliver remains authoritative.
		var skip bool
		if a.db.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM deliveries WHERE id=?1 AND (done=1 OR attempts>=3 OR retry>?2))
			OR (?3<>'email' AND EXISTS(SELECT 1 FROM devices WHERE id=?3 AND retry>?2))`,
			key, now(), t.id).Scan(&skip) != nil || skip {
			return
		}
		if t.id == "email" {
			mail.add(t.uid, key, send)
		} else {
			push.add(t.uid, key, send)
		}
	}
	for ctx.Err() == nil {
		a.pruneExpired()
		a.dispatch(ctx, enqueue)
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
	}
}

func (a *App) pruneExpired() {
	at := now()
	a.db.Exec("DELETE FROM challenges WHERE expires<=?", at)
	a.db.Exec("DELETE FROM limits WHERE expires<=?", at)
	a.db.Exec("DELETE FROM sessions WHERE expires<=?", at)
	a.db.Exec("DELETE FROM deliveries WHERE ts<?", at-86400*15)
	a.db.Exec("DELETE FROM subscription_changes WHERE at<?", at-changeLifetime)
	a.db.Exec("DELETE FROM recent_changes WHERE at<?", at-86400)
	a.db.Exec("DELETE FROM task_progress WHERE ends<?", at-86400*90)
	a.pruneAssistants()
}

type target struct {
	uid, id, data string
	prefs         Prefs
}

const recipients = `SELECT id,'email',email,prefs FROM accounts
 WHERE CASE WHEN email IS NOT NULL AND json_valid(prefs) THEN json_extract(prefs,'$.email') END=1
 AND id NOT IN (SELECT uid FROM paused_notifications)
 UNION ALL SELECT d.uid,d.id,d.body,a.prefs FROM active_devices d JOIN accounts a ON a.id=d.uid WHERE d.uid NOT IN (SELECT uid FROM paused_notifications)`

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
func (a *App) dispatch(ctx context.Context, enqueue enqueueDelivery) {
	all, e := targets(a.db)
	if e != nil {
		return
	}
	a.dispatchChanges(ctx, all, enqueue)
	a.dispatchCodes(ctx, all, now(), enqueue)
	if len(all) == 0 || ctx.Err() != nil {
		return
	}
	a.dispatchTasks(ctx, all, time.Now(), enqueue)
	events, e := a.allEvents()
	if e != nil {
		return
	}
	for _, ev := range events {
		at := time.Now()
		if !mayRemind(ev, at) {
			continue
		}
		for _, t := range all {
			if ctx.Err() != nil {
				return
			}
			rule, ok := t.prefs.match(ev)
			if !ok || t.prefs.completed(ev) {
				continue
			}
			for _, d := range reminders(ev, rule, at) {
				enqueue(t, reminderKey(t, ev.ID, d), func() { a.send(ctx, t, ev, d) })
			}
		}
	}
}
func reminderKey(t target, id string, d due) string {
	return digest(strings.Join([]string{t.uid, t.id, id, d.label, utc(d.at)}, "/"))
}

func (a *App) send(ctx context.Context, t target, ev Event, d due) {
	var rev int
	var raw string
	var prefs Prefs
	if ev.Drop != "" && ev.ID == ev.Drop+"-live" {
		if a.db.QueryRow("SELECT json_extract(body,'$.revision') FROM code_drops WHERE id=?", ev.Drop).Scan(&rev) != nil || rev != ev.Sequence {
			return
		}
	} else if a.db.QueryRow(`SELECT sequence FROM events WHERE id=? AND NOT EXISTS(
      SELECT 1 FROM doc_revisions v WHERE v.doc=events.doc AND rev>1 AND settled=0 AND rev=(SELECT max(rev) FROM doc_revisions WHERE doc=events.doc))`, ev.ID).Scan(&rev) != nil || rev != ev.Sequence {
		return
	}
	if a.db.QueryRow("SELECT prefs FROM accounts WHERE id=? AND id NOT IN (SELECT uid FROM paused_notifications)", t.uid).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &prefs) != nil {
		return
	}
	if r, ok := prefs.match(ev); !ok || prefs.completed(ev) || !slices.Contains(reminders(ev, r, time.Now()), d) {
		return
	}
	for _, id := range ev.Aliases {
		var sent bool
		if a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM deliveries WHERE id=? AND done=1)", reminderKey(t, id, d)).Scan(&sent) != nil || sent {
			return
		}
	}
	key := reminderKey(t, ev.ID, d)
	title := findGame(ev.Game).Name + " · " + scheduleTitle(ev.Kind, ev.Title)
	body := d.at.In(cn).Format("01 月 02 日 15:04") + " " + d.label + "（北京时间）"
	a.deliver(ctx, t, key, notification{
		path: eventPath(ev.ID), title: title, body: body,
		email: func() mailContent { return scheduleMail(ev, d) },
	})
}

func eventPath(id string) string { return "/?event=" + url.QueryEscape(id) }

type notification struct {
	path, title, body string
	// Format the longer email only after deduplication and channel checks.
	email func() mailContent
}

// Revalidate the destination and claim the attempt in one statement. A
// queued job cannot claim a stale session, a replacement device or an email
// address that has been changed or disabled since the sweep.
const claimDeliverySQL = `INSERT INTO deliveries(id,uid,channel,ts,attempts,retry,done)
 SELECT ?1,?2,?3,unixepoch(),1,unixepoch()+90,0
 WHERE NOT EXISTS(SELECT 1 FROM paused_notifications WHERE uid=?2)
 AND CASE WHEN ?3='email' THEN EXISTS(
   SELECT 1 FROM accounts WHERE id=?2 AND email=?4 AND json_extract(prefs,'$.email')=1)
 ELSE EXISTS(
   SELECT 1 FROM active_devices WHERE id=?3 AND uid=?2 AND body=?4 AND retry<=unixepoch())
 END
 ON CONFLICT(id) DO UPDATE SET attempts=attempts+1,retry=excluded.retry
 WHERE done=0 AND retry<=unixepoch() AND attempts<3`

func (a *App) deliver(ctx context.Context, t target, key string, n notification) {
	if ctx.Err() != nil {
		return
	}
	smtp := a.smtp.Load()
	if t.id == "email" && !smtp.Enabled {
		return // Do not consume delivery attempts while email is paused.
	}
	res, e := a.db.ExecContext(ctx, claimDeliverySQL, key, t.uid, t.id, t.data)
	if e != nil {
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return
	}
	if t.id == "email" {
		e = a.sendMail(ctx, *smtp, t.data, n.path, n.email())
	} else {
		var sub webpush.Subscription
		raw, err := a.unseal(t.data)
		if err != nil || json.Unmarshal([]byte(raw), &sub) != nil || !a.validPushEndpoint(sub.Endpoint) {
			return
		}
		result, err := webpush.SendNotificationWithContext(ctx, []byte(pack(map[string]string{"title": n.title, "body": n.body, "url": a.origin + n.path, "tag": key})), &sub, &webpush.Options{
			TTL: 300, HTTPClient: a.pushClient, Subscriber: env("VAPID_CONTACT", a.origin), VAPIDPrivateKey: a.vapidPriv, VAPIDPublicKey: a.vapidPub,
		})
		status := 0
		if err == nil {
			result.Body.Close()
			status = result.StatusCode
		}
		// A late response must never remove or penalize a newer registration.
		switch {
		case status == 404 || status == 410:
			a.db.Exec("DELETE FROM devices WHERE id=? AND uid=? AND body=?", t.id, t.uid, t.data)
			return
		case status/100 != 2:
			if ctx.Err() == nil {
				a.db.Exec(`UPDATE devices SET failures=min(failures+1,4),
					retry=unixepoch()+min(30 << failures,300) WHERE id=? AND uid=? AND body=?`, t.id, t.uid, t.data)
			}
			return
		default:
			a.db.Exec("UPDATE devices SET failures=0,retry=0 WHERE id=? AND uid=? AND body=? AND failures>0", t.id, t.uid, t.data)
		}
	}
	if e == nil {
		a.db.Exec("UPDATE deliveries SET done=1 WHERE id=?", key)
	}
}
