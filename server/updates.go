package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"
)

// Keep only the fields necessary to compare dates and recheck subscriptions.
// Never put a subscriber's address, delivery credentials or a document body here.
type changeStamp struct {
	ID        string `json:"id"`
	Game      string `json:"game"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Tentative bool   `json:"tentative"`
	Cancelled bool   `json:"cancelled"`
}

func stamp(e Event) changeStamp {
	return changeStamp{e.ID, e.Game, e.Kind, e.Title, e.Start, e.End, e.Tentative, e.Cancelled}
}
func (s changeStamp) event() Event {
	return Event{ID: s.ID, Game: s.Game, Kind: s.Kind, Title: s.Title, Start: s.Start, End: s.End, Tentative: s.Tentative, Cancelled: s.Cancelled}
}

func (s changeStamp) forDisplay() changeStamp {
	s.Title = scheduleTitle(s.Kind, s.Title)
	return s
}

type subscriptionChange struct {
	ID       int64       `json:"id"`
	At       int64       `json:"at"`
	Reason   string      `json:"reason"`
	Previous changeStamp `json:"previous"`
	Current  changeStamp `json:"current"`
}

func followsChange(p Prefs, ev Event) bool {
	ev.Tentative = false // a withdrawn time still belongs to the affected subscriber
	_, ok := p.match(ev)
	return ok && !p.completed(ev)
}

const changeLifetime = 30 * 86400

// Capture the audience at publication, including calendar-only users. Retain the
// original time across successive unread edits. A newer edit always gets a new
// receipt ID so acknowledging an older browser snapshot cannot hide it.
func recordSubscriptionChange(tx *sql.Tx, old, ev Event) error {
	if old.ID == "" || changeReason(old, ev) == "" || (!relevant(old, time.Now()) && !relevant(ev, time.Now())) {
		return nil
	}
	if _, err := tx.Exec(`INSERT INTO recent_changes(event,at,previous,current) VALUES(?,?,?,?)
 ON CONFLICT(event) DO UPDATE SET at=excluded.at,previous=excluded.previous,current=excluded.current`, ev.ID, now(), pack(stamp(old)), pack(stamp(ev))); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT a.id,a.prefs,coalesce(c.previous,'') FROM accounts a
 LEFT JOIN subscription_changes c ON c.uid=a.id AND c.event=? AND c.seen=0 AND c.at>=?
 WHERE json_type(a.prefs,?) IS NOT NULL OR json_type(a.prefs,?) IS NOT NULL`, ev.ID, now()-changeLifetime, "$.games."+ev.Game, "$.overrides."+ev.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	recipients := map[string]changeStamp{}
	for rows.Next() {
		var uid, body, first string
		if err = rows.Scan(&uid, &body, &first); err != nil {
			return err
		}
		var p Prefs
		if err = json.Unmarshal([]byte(body), &p); err != nil {
			return err
		}
		if !followsChange(p, ev) {
			continue
		}
		before := stamp(old)
		if first != "" {
			if err = json.Unmarshal([]byte(first), &before); err != nil {
				return err
			}
		}
		if changeReason(before.event(), ev) != "" {
			recipients[uid] = before
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM subscription_changes WHERE event=?", ev.ID); err != nil {
		return err
	}
	for uid, before := range recipients {
		if _, err = tx.Exec("INSERT INTO subscription_changes(uid,event,at,previous,current) VALUES(?,?,?,?,?)", uid, ev.ID, now(), pack(before), pack(stamp(ev))); err != nil {
			return err
		}
	}
	return nil
}
func (a *App) listChanges(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var prefs Prefs
	var raw string
	if internal(w, a.db.QueryRow("SELECT prefs FROM accounts WHERE id=?", uid).Scan(&raw)) || internal(w, json.Unmarshal([]byte(raw), &prefs)) {
		return
	}
	rows, err := a.db.Query(`SELECT id,at,previous,current FROM subscription_changes
 WHERE uid=? AND seen=0 AND at>=? ORDER BY id DESC`, uid, now()-changeLifetime)
	if internal(w, err) {
		return
	}
	sendChanges(w, rows, &prefs)
}
func (a *App) recentChanges(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(`SELECT id,at,previous,current FROM recent_changes WHERE at>=? ORDER BY at DESC,id DESC LIMIT 12`, now()-86400)
	if !internal(w, err) {
		sendChanges(w, rows, nil)
	}
}
func sendChanges(w http.ResponseWriter, rows *sql.Rows, prefs *Prefs) {
	defer rows.Close()
	list := []subscriptionChange{}
	for rows.Next() {
		var c subscriptionChange
		var before, after string
		if internal(w, rows.Scan(&c.ID, &c.At, &before, &after)) || internal(w, json.Unmarshal([]byte(before), &c.Previous)) || internal(w, json.Unmarshal([]byte(after), &c.Current)) {
			return
		}
		ev := c.Current.event()
		if prefs != nil && !followsChange(*prefs, ev) {
			continue
		}
		c.Reason = changeReason(c.Previous.event(), ev)
		c.Previous, c.Current = c.Previous.forDisplay(), c.Current.forDisplay()
		list = append(list, c)
		if len(list) >= 50 {
			break
		}
	}
	// A full page breaks early. Return SQLite's single connection to the
	// pool before writing a response to a potentially slow client.
	if !internal(w, rows.Close()) && !internal(w, rows.Err()) {
		respond(w, list)
	}
}
func (a *App) markChanges(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var req struct {
		IDs  []int64
		Seen *bool
	}
	if !read(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 50 || req.Seen == nil {
		fail(w, 400, "请选择要更新的变动")
		return
	}
	_, err := a.db.Exec("UPDATE subscription_changes SET seen=? WHERE uid=? AND seen<>? AND id IN (SELECT value FROM json_each(?))", *req.Seen, uid, *req.Seen, pack(req.IDs))
	if !internal(w, err) {
		respond(w, true)
	}
}
