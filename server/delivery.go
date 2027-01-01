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
	a.dispatchAt(ctx, all, time.Now(), enqueue)
}

// A sweep shares one cutoff across sources. Keep the final checks in the
// worker: preferences, event revisions and progress can change in the queue.
type deliveryCandidate struct {
	key      string
	prepare  func() *notification
	separate bool
}

type collectDelivery func(target, deliveryCandidate)

func (a *App) dispatchAt(ctx context.Context, all []target, at time.Time, enqueue enqueueDelivery) {
	type mailbox struct{ uid, address string }
	batches := make(map[mailbox][]deliveryCandidate)
	collect := func(t target, job deliveryCandidate) {
		if t.id == "email" && !a.smtp.Load().Enabled {
			return
		}
		// Avoid filling bounded queues with reminders already handled on
		// earlier sweeps. The atomic claim at send time is authoritative.
		var skip bool
		if a.db.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM deliveries WHERE id=?1 AND (done=1 OR attempts>=3 OR retry>?2))
			OR (?3<>'email' AND EXISTS(SELECT 1 FROM devices WHERE id=?3 AND retry>?2))`,
			job.key, now(), t.id).Scan(&skip) != nil || skip {
			return
		}
		if t.id != "email" || job.separate {
			enqueue(t, job.key, func() {
				if n := job.prepare(); n != nil {
					a.deliver(ctx, t, job.key, *n)
				}
			})
			return
		}
		dest := mailbox{t.uid, t.data}
		batches[dest] = append(batches[dest], job)
	}
	a.dispatchChanges(ctx, all, collect)
	a.dispatchCodes(ctx, all, at.Unix(), collect)
	if len(all) == 0 || ctx.Err() != nil {
		return
	}
	a.dispatchTasks(ctx, all, at, collect)
	a.dispatchSchedules(ctx, all, at, collect)
	for _, t := range all {
		if ctx.Err() != nil {
			return
		}
		if t.id != "email" {
			continue
		}
		jobs := batches[mailbox{t.uid, t.data}]
		if len(jobs) > 0 {
			enqueue(t, mailQueueKey(jobs), func() { a.deliverMail(ctx, t, jobs) })
		}
	}
}

// Deduplicate identical pending batches without blocking newly due items
// behind an older sweep. Each member retains its own durable delivery ID.
func mailQueueKey(jobs []deliveryCandidate) string {
	if len(jobs) == 1 {
		return jobs[0].key
	}
	keys := make([]string, len(jobs))
	for i, job := range jobs {
		keys[i] = job.key
	}
	slices.Sort(keys)
	return digest(pack(keys))
}

func (a *App) dispatchSchedules(ctx context.Context, all []target, at time.Time, collect collectDelivery) {
	events, e := a.allEvents()
	if e != nil {
		return
	}
	for _, ev := range events {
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
				collect(t, deliveryCandidate{
					key:     reminderKey(t, ev.ID, d),
					prepare: func() *notification { return a.scheduleNotification(t, ev, d) },
				})
			}
		}
	}
}
func reminderKey(t target, id string, d due) string {
	return digest(strings.Join([]string{t.uid, t.id, id, d.label, utc(d.at)}, "/"))
}

func (a *App) scheduleNotification(t target, ev Event, d due) *notification {
	var rev int
	var raw string
	var prefs Prefs
	if ev.Drop != "" && ev.ID == ev.Drop+"-live" {
		if a.db.QueryRow("SELECT json_extract(body,'$.revision') FROM code_drops WHERE id=?", ev.Drop).Scan(&rev) != nil || rev != ev.Sequence {
			return nil
		}
	} else if a.db.QueryRow(`SELECT sequence FROM events WHERE id=? AND NOT EXISTS(
      SELECT 1 FROM doc_revisions v WHERE v.doc=events.doc AND rev>1 AND settled=0 AND rev=(SELECT max(rev) FROM doc_revisions WHERE doc=events.doc))`, ev.ID).Scan(&rev) != nil || rev != ev.Sequence {
		return nil
	}
	if a.db.QueryRow("SELECT prefs FROM accounts WHERE id=? AND id NOT IN (SELECT uid FROM paused_notifications)", t.uid).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &prefs) != nil {
		return nil
	}
	if r, ok := prefs.match(ev); !ok || prefs.completed(ev) || !slices.Contains(reminders(ev, r, time.Now()), d) {
		return nil
	}
	for _, id := range ev.Aliases {
		var sent bool
		if a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM deliveries WHERE id=? AND done=1)", reminderKey(t, id, d)).Scan(&sent) != nil || sent {
			return nil
		}
	}
	title := findGame(ev.Game).Name + " · " + scheduleTitle(ev.Kind, ev.Title)
	body := d.at.In(cn).Format("01 月 02 日 15:04") + " " + d.label + "（北京时间）"
	return &notification{
		path: eventPath(ev.ID), title: title, body: body,
		email: func() mailContent { return scheduleMail(ev, d) },
	}
}

func eventPath(id string) string { return "/?event=" + url.QueryEscape(id) }

type notification struct {
	path, title, body string
	// Format the longer email only after deduplication and channel checks.
	email func() mailContent
	after func()
}

// Revalidate the destination and claim the attempt in one statement. A
// queued job cannot claim a stale session, a replacement device or an email
// address that has been changed or disabled since the sweep.
const claimDeliverySQL = `INSERT INTO deliveries(id,uid,channel,ts,attempts,retry,done)
 SELECT value,?2,?3,unixepoch(),1,unixepoch()+90,0 FROM json_each(?1)
 WHERE NOT EXISTS(SELECT 1 FROM paused_notifications WHERE uid=?2)
 AND CASE WHEN ?3='email' THEN EXISTS(
   SELECT 1 FROM accounts WHERE id=?2 AND email=?4 AND json_extract(prefs,'$.email')=1)
 ELSE EXISTS(
   SELECT 1 FROM active_devices WHERE id=?3 AND uid=?2 AND body=?4 AND retry<=unixepoch())
 END
 ON CONFLICT(id) DO UPDATE SET attempts=attempts+1,retry=excluded.retry
 WHERE done=0 AND retry<=unixepoch() AND attempts<3`

func (a *App) deliverMail(ctx context.Context, t target, jobs []deliveryCandidate) {
	ready := make(map[string]*notification, len(jobs))
	var keys []string
	for _, job := range jobs {
		if ctx.Err() != nil {
			return
		}
		if ready[job.key] != nil {
			continue
		}
		if n := job.prepare(); n != nil {
			if n.after != nil {
				defer n.after()
			}
			ready[job.key] = n
			keys = append(keys, job.key)
		}
	}
	smtp := a.smtp.Load()
	if len(keys) == 0 || !smtp.Enabled {
		return
	}
	// Another sweep may have claimed a subset while we waited. Include
	// only IDs returned by this statement and release SQLite before SMTP.
	rows, err := a.db.QueryContext(ctx, claimDeliverySQL+" RETURNING id", pack(keys), t.uid, t.id, t.data)
	if err != nil {
		return
	}
	var claimed []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return
		}
		claimed = append(claimed, key)
	}
	if rows.Close() != nil || rows.Err() != nil || len(claimed) == 0 {
		return
	}
	items := make([]mailSection, 0, len(claimed))
	for _, key := range claimed {
		n := ready[key]
		items = append(items, mailSection{n.email(), n.path})
	}
	content, path := items[0].mailContent, items[0].Path
	if len(items) > 1 {
		content, path = digestMail(items), ""
	}
	if a.sendMail(ctx, *smtp, t.data, path, content) == nil {
		a.db.Exec("UPDATE deliveries SET done=1 WHERE id IN (SELECT value FROM json_each(?))", pack(claimed))
	}
}

func (a *App) deliver(ctx context.Context, t target, key string, n notification) {
	if ctx.Err() != nil {
		return
	}
	if t.id == "email" {
		a.deliverMail(ctx, t, []deliveryCandidate{{key: key, prepare: func() *notification { return &n }}})
		return
	}
	if n.after != nil {
		defer n.after()
	}
	res, e := a.db.ExecContext(ctx, claimDeliverySQL, pack([]string{key}), t.uid, t.id, t.data)
	if e != nil {
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return
	}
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
	a.db.Exec("UPDATE deliveries SET done=1 WHERE id=?", key)
}
