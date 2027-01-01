package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

type scheduleChange struct {
	Event      string `json:"event"`
	Title      string `json:"title"`
	Reason     string `json:"reason"`
	Before     string `json:"before"`
	After      string `json:"after"`
	Recipients int    `json:"recipients"`
	Channels   int    `json:"channels"`
}

func changeReason(old, ev Event) string {
	switch {
	case old.ID == "":
		if !ev.Tentative && !ev.Cancelled {
			return "新增日程"
		}
	case ev.Cancelled && !old.Cancelled:
		return "日程取消"
	case ev.Tentative && !old.Tentative:
		return "原时间已撤回"
	case ev.Cancelled || ev.Tentative:
	case old.Cancelled:
		return "日程恢复"
	case old.Tentative:
		return "时间已确认"
	case old.Start != ev.Start || old.End != ev.End:
		return "时间变更"
	}
	return ""
}
func timeLabel(ev Event) string {
	fmtDate := func(raw string) string {
		if at, e := time.Parse(time.RFC3339, raw); e == nil {
			if at.Second() != 0 {
				return at.In(cn).Format("2006-01-02 15:04:05")
			}
			return at.In(cn).Format("2006-01-02 15:04")
		}
		return raw
	}
	switch {
	case ev.ID == "":
		return ""
	case ev.Cancelled:
		return "已取消"
	case ev.Tentative:
		return "待确认"
	case ev.Start == "":
		return fmtDate(ev.End) + " 截止"
	case ev.End == "":
		return fmtDate(ev.Start) + " 开始"
	default:
		return fmtDate(ev.Start) + " 至 " + fmtDate(ev.End)
	}
}
func relevant(ev Event, at time.Time) bool {
	if ev.ID == "" {
		return false
	}
	last := ev.End
	if last == "" {
		last = ev.Start
	}
	if t, err := time.Parse(time.RFC3339, last); err == nil {
		return !t.Before(at)
	}
	return last >= at.In(cn).Format(time.DateOnly)
}
func (p Prefs) wantsChange(ev Event) bool {
	// A withdrawal refers to an existing subscription, even when no new time is known.
	ev.Tentative = false
	_, ok := p.match(ev)
	return ok && !p.MuteChanges && !p.completed(ev) && !p.muted(ev)
}

// Capture the audience and the revision in the publication transaction. Only
// store a fingerprint of the destination. Never deliver old changes to a new
// subscriber or to an address bound after publication.
func recordChange(tx *sql.Tx, old, ev Event) (scheduleChange, error) {
	c := scheduleChange{Event: ev.ID, Title: ev.Title, Reason: changeReason(old, ev), Before: timeLabel(old), After: timeLabel(ev)}
	at := time.Now()
	if c.Reason == "" || !relevant(old, at) && !relevant(ev, at) {
		return c, nil
	}
	if err := recordSubscriptionChange(tx, old, ev); err != nil {
		return c, err
	}
	all, err := targets(tx)
	if err != nil {
		return c, err
	}
	users := map[string]bool{}
	for _, t := range all {
		if !t.prefs.wantsChange(ev) {
			continue
		}
		id := digest(strings.Join([]string{"change", t.uid, t.id, ev.ID, pack(ev.Sequence)}, "/"))
		_, err = tx.Exec(`INSERT INTO change_outbox(event,uid,channel,destination,created,previous,current,delivery)
          VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(event,uid,channel) DO UPDATE SET
          previous=CASE WHEN destination=excluded.destination THEN previous ELSE excluded.previous END,
          created=excluded.created,current=excluded.current,destination=excluded.destination,delivery=excluded.delivery`,
			ev.ID, t.uid, t.id, digest(t.data), at.Unix(), pack(old), pack(ev), id)
		if err != nil {
			return c, err
		}
		users[t.uid] = true
		c.Channels++
	}
	c.Recipients = len(users)
	return c, nil
}

type changeJob struct {
	uid, channel, destination, key string
	old, ev                        Event
}

// Probe the delivery PK for each queued job. Materializing all historical
// delivery IDs here is expensive even when there are no pending jobs.
const pruneChangesSQL = `DELETE FROM change_outbox WHERE created<? OR EXISTS (
 SELECT 1 FROM deliveries d WHERE d.id=change_outbox.delivery AND (d.done=1 OR d.attempts>=3))`

func (a *App) dispatchChanges(ctx context.Context, all []target, collect collectDelivery) {
	// Coalesce a chain of edits into the latest schedule relative to the
	// subscriber's last version. Retire exhausted jobs across restarts.
	_, e := a.db.Exec(pruneChangesSQL, now()-86400)
	if e != nil {
		return
	}
	rows, e := a.db.Query(`SELECT uid,channel,destination,delivery,previous,current FROM change_outbox o
        WHERE (channel<>'email' OR ?) AND NOT EXISTS(SELECT 1 FROM deliveries WHERE id=o.delivery AND retry>?)
        AND NOT EXISTS(SELECT 1 FROM devices WHERE id=o.channel AND retry>unixepoch())
        ORDER BY created LIMIT 200`, a.smtp.Load().Enabled, now())
	if e != nil {
		return
	}
	var jobs []changeJob
	for rows.Next() {
		var j changeJob
		var old, current string
		if rows.Scan(&j.uid, &j.channel, &j.destination, &j.key, &old, &current) == nil &&
			json.Unmarshal([]byte(old), &j.old) == nil && json.Unmarshal([]byte(current), &j.ev) == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()
	recipients := map[[2]string]target{}
	for _, t := range all {
		recipients[[2]string{t.uid, t.id}] = t
	}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return
		}
		t, ok := recipients[[2]string{j.uid, j.channel}]
		if !ok || digest(t.data) != j.destination || !t.prefs.wantsChange(j.ev) || changeReason(j.old, j.ev) == "" {
			a.db.Exec("DELETE FROM change_outbox WHERE delivery=?", j.key)
			continue
		}
		collect(t, deliveryCandidate{key: j.key, prepare: func() *notification { return a.changeNotification(t, j) }})
	}
}
func (a *App) changeNotification(t target, j changeJob) *notification {
	var event, p string
	var paused, pending bool
	err := a.db.QueryRow(`SELECT e.body,a.prefs,EXISTS(SELECT 1 FROM paused_notifications WHERE uid=a.id),
        d.state IN ('queued','processing') FROM change_outbox o JOIN accounts a ON a.id=o.uid
        JOIN events e ON e.id=o.event JOIN docs d ON d.id=e.doc
        WHERE o.delivery=? AND o.created>=unixepoch()-86400`, j.key).Scan(&event, &p, &paused, &pending)
	if err != nil || pending {
		return nil
	}
	var ev Event
	var prefs Prefs
	if json.Unmarshal([]byte(event), &ev) != nil || json.Unmarshal([]byte(p), &prefs) != nil {
		return nil
	}
	if paused || !prefs.wantsChange(ev) || t.id == "email" && !prefs.Email ||
		changeReason(j.ev, ev) != "" || !relevant(j.old, time.Now()) && !relevant(ev, time.Now()) {
		a.db.Exec("DELETE FROM change_outbox WHERE delivery=?", j.key)
		return nil
	}
	reason := changeReason(j.old, ev)
	body := "现为 " + timeLabel(ev)
	if j.old.ID != "" {
		body = "原为 " + timeLabel(j.old) + "\n" + body
	}
	body += "（北京时间）"
	title := findGame(ev.Game).Name + " · " + scheduleTitle(ev.Kind, ev.Title)
	return &notification{
		path: eventPath(ev.ID), title: reason + " · " + title, body: body,
		email: func() mailContent { return changeMail(j.old, ev) },
		after: func() {
			a.db.Exec(`DELETE FROM change_outbox WHERE delivery=? AND EXISTS(
        SELECT 1 FROM deliveries WHERE id=delivery AND (done=1 OR attempts>=3))`, j.key)
		},
	}
}
