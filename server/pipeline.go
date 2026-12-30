package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (a *App) parseLoop(ctx context.Context) {
	for ctx.Err() == nil {
		worked, e := a.process(ctx)
		if e != nil {
			log.Printf("pipeline: %v", e)
		}
		if worked && e == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-a.parse:
		case <-time.After(10 * time.Second):
		}
	}
}
func (a *App) process(ctx context.Context) (bool, error) {
	c, e := a.config()
	if e != nil {
		return false, e
	}
	var body, hash, id string
	var attempts int
	started := time.Now()
	// Claim the next job before calling a model. A manual retry can target
	// archived announcements without changing when they were last seen.
	a.parserMu.Lock()
	e = a.db.QueryRow(`UPDATE docs SET state='processing',updated=?,note='正在解析' WHERE id=(
 SELECT d.id FROM docs d LEFT JOIN manual_jobs m ON d.id=m.doc
 WHERE d.state IN ('queued','retry') AND d.retry<=? AND (d.seen>? OR m.requested>?)
 AND d.id NOT IN (SELECT value FROM json_each(?) WHERE value IS NOT NULL)
 ORDER BY m.requested DESC,(SELECT rev>1 AND settled=0 FROM doc_revisions v WHERE v.doc=d.id ORDER BY rev DESC LIMIT 1) DESC,
 d.priority DESC,d.updated DESC,d.id LIMIT 1)
 RETURNING id,body,hash,attempts`, now(), now(), now()-86400*7, now()-86400*7, pack(a.activeDocs)).Scan(&id, &body, &hash, &attempts)
	if e == nil {
		a.activeDocs = append(a.activeDocs, id)
	}
	a.parserMu.Unlock()
	if e == sql.ErrNoRows {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	// Exclude this ID until we exit, even if ingestion queues a newer revision
	// while a model is processing the old one. Other workers can take other IDs.
	defer func() {
		a.parserMu.Lock()
		a.activeDocs = slices.DeleteFunc(a.activeDocs, func(s string) bool { return s == id })
		a.parserMu.Unlock()
	}()
	// Return interrupted jobs to the queue. A newer edit already has its own state.
	done := false
	defer func() {
		if !done {
			a.db.Exec("UPDATE docs SET state='queued',updated=unixepoch(),note='解析中断，等待重试',retry=0 WHERE id=? AND state='processing'", id)
		}
	}()
	var trace parseTrace
	var d Document
	if e = json.Unmarshal([]byte(body), &d); e != nil {
		return false, e
	}
	var events []Event
	state, note := "rules", "规则解析"
	retry := int64(0)
	if c.Enabled && c.key != "" && (c.Images || d.Text != "") {
		a.parserMu.Lock()
		if c.Revision > a.cooldownRevision {
			a.cooldownRevision = c.Revision
			a.cooldownUntil = 0
			a.failures = 0
		}
		until := a.cooldownUntil
		a.parserMu.Unlock()
		if now() < until {
			e = errService
		} else {
			events, e = a.extractWithTrace(ctx, c, d, &trace)
			if e == nil && slices.ContainsFunc(trace.Reads, func(r *modelRead) bool { return r.Verification }) && unconfirmed(events) {
				e = errReread
			}
			a.parserMu.Lock()
			if c.Revision == a.cooldownRevision && now() >= a.cooldownUntil {
				if errors.Is(e, errService) {
					a.failures++
					a.cooldownUntil = now() + int64(60<<min(a.failures-1, 6))
				} else {
					a.failures = 0
				}
			}
			until = a.cooldownUntil
			a.parserMu.Unlock()
		}
		if ctx.Err() != nil {
			return false, nil
		}
		if e == nil && len(events) == 0 {
			// An empty array can be a valid result (e.g. a policy notice).
			// Try the deterministic parser once, then cache either outcome.
			state, note = "rules", "模型没有返回日程，已用规则补查"
		} else if e == nil {
			state, note = "ai", "Responses 解析"
		} else {
			state = "retry"
			note = e.Error() + "，已退回规则"
			retry = now() + int64(60<<min(attempts, 7))
			if errors.Is(e, errService) {
				retry = max(retry, until)
			} else if !errors.Is(e, errBudget) && attempts >= 2 {
				// Don't burn the entire budget on a permanently malformed document.
				state = "rules"
				retry = 0
			}
			if errors.Is(e, errBudget) {
				next := time.Now().In(cn).AddDate(0, 0, 1)
				retry = time.Date(next.Year(), next.Month(), next.Day(), 0, 0, 5, 0, cn).Unix()
			}
		}
	} else if c.Enabled && c.key == "" {
		note = "未设置密钥，使用规则"
	} else if c.Enabled && !c.Images && d.Text == "" {
		note = "图片识别已关闭，使用规则"
	}
	if state != "ai" {
		for _, fallback := range rules(d) {
			duplicate := slices.ContainsFunc(events, func(ev Event) bool {
				return !ev.Tentative && ev.Kind == fallback.Kind && ev.Start == fallback.Start && ev.End == fallback.End
			})
			if !duplicate {
				events = append(events, fallback)
			}
		}
	}
	if len(events) == 0 && state == "rules" {
		state = "skipped"
		note += " · 未发现可确认的时间"
	}
	if len(events) > 0 {
		for _, ev := range events {
			if ev.Tentative {
				note += " · 含待确认的海报时间"
				break
			}
		}
	}
	t, e := a.db.Begin()
	if e != nil {
		return false, e
	}
	defer t.Rollback()
	// A response racing with an edited announcement or model setting is stale.
	result, e := t.Exec(`UPDATE docs SET state=?,note=?,updated=?,attempts=attempts+1,retry=? WHERE id=? AND state='processing' AND hash=? AND COALESCE((SELECT rev FROM config WHERE id=1),0)=?`, state, note, now(), retry, d.ID, hash, c.Revision)
	if e != nil {
		return false, e
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return true, nil
	}
	var settled bool
	if e = t.QueryRow("SELECT rev,settled FROM doc_revisions WHERE doc=? ORDER BY rev DESC LIMIT 1", d.ID).Scan(&trace.Revision, &settled); e != nil {
		return false, e
	}
	edited := trace.Revision > 1 && !settled
	if e = publish(t, d, events, state, edited, &trace); e != nil {
		return false, e
	}
	if len(trace.Retained) > 0 {
		note += fmt.Sprintf(" · 沿用此前 %d 项日程", len(trace.Retained))
		if _, e = t.Exec("UPDATE docs SET note=? WHERE id=?", note, d.ID); e != nil {
			return false, e
		}
	}
	if state != "retry" {
		if _, e = t.Exec("UPDATE doc_revisions SET settled=1 WHERE doc=? AND rev=?", d.ID, trace.Revision); e != nil {
			return false, e
		}
	}
	trace.Duration = time.Since(started).Milliseconds()
	// Snapshot of this document after publication, before cross-document review.
	trace.Results, e = fetchEvents(t, "WHERE doc=? ORDER BY id", d.ID)
	if e != nil {
		return false, e
	}
	if _, e = t.Exec("INSERT INTO doc_history(doc,at,state,note,retry,trace) VALUES(?,?,?,?,?,?)", d.ID, now(), state, note, retry, pack(trace)); e != nil {
		return false, e
	}
	if state != "retry" {
		if _, e = t.Exec("DELETE FROM poster_pages WHERE doc=?", d.ID); e != nil {
			return false, e
		}
		if _, e = t.Exec("DELETE FROM manual_jobs WHERE doc=?", d.ID); e != nil {
			return false, e
		}
	}
	if e = t.Commit(); e != nil {
		return false, e
	}
	done = true
	return true, nil
}

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

func fetchEvents(q queryer, clause string, args ...any) ([]Event, error) {
	rows, e := q.Query("SELECT body,sequence,updated FROM events "+clause, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var raw string
		var ev Event
		var seq int
		var at int64
		if e = rows.Scan(&raw, &seq, &at); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &ev); e != nil {
			return nil, e
		}
		ev.Sequence = seq
		ev.Updated = at
		out = append(out, ev)
	}
	return out, rows.Err()
}
func baseSchedules(q queryer) ([]Event, error) {
	// publicSchedules establishes its own deterministic priority including ID.
	// Avoid extracting JSON and sorting the entire table twice.
	all, e := fetchEvents(q, "")
	if e != nil {
		return nil, e
	}
	return publicSchedules(all), nil
}
func (a *App) allEvents() ([]Event, error) {
	list, e := reviewedSchedules(a.db)
	if e != nil {
		return nil, e
	}
	drops, e := recentDrops(a.db, now())
	if e != nil {
		return nil, e
	}
	return projectDrops(list, drops), nil
}
func (a *App) listEvents(w http.ResponseWriter, r *http.Request) {
	all, e := a.allEvents()
	if internal(w, e) {
		return
	}
	q := r.URL.Query()
	result := []Event{}
	var versions []string
	for _, ev := range all {
		if q.Get("game") != "" && q.Get("game") != ev.Game || q.Get("type") != "" && q.Get("type") != ev.Kind {
			continue
		}
		end := ev.End
		if end == "" {
			end = ev.Start
		}
		if q.Get("from") > end || q.Get("to") != "" && ev.when() > q.Get("to")+"T23:59:59+08:00" {
			continue
		}
		if ev.Kind == "version" {
			versions = append(versions, ev.Doc)
		}
		result = append(result, ev.forDisplay())
	}
	// The original headline often carries the version name missing from
	// a generic maintenance entry. Read only matching titles in one query.
	if len(versions) > 0 {
		rows, err := a.db.Query(`SELECT id,json_extract(body,'$.Title') FROM docs WHERE id IN (SELECT value FROM json_each(?))`, pack(versions))
		if internal(w, err) {
			return
		}
		defer rows.Close()
		titles := map[string]string{}
		for rows.Next() {
			var id, title string
			if internal(w, rows.Scan(&id, &title)) {
				return
			}
			titles[id] = title
		}
		if internal(w, rows.Err()) {
			return
		}
		for i, ev := range result {
			if ev.Kind == "version" {
				result[i].SourceTitle = titles[ev.Doc]
			}
		}
	}
	respond(w, result)
}
func (a *App) detail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if strings.HasPrefix(id, "codes-") {
		ds, e := publicDropByID(a.db, strings.TrimSuffix(id, "-live"))
		if internal(w, e) {
			return
		}
		if len(ds) == 0 {
			http.NotFound(w, r)
			return
		}
		d := ds[0].publicAt(now())
		if d.Category == "" {
			status, _ := a.codeStatus(d.Game)
			d.Checked = status.Success
		} else if strings.HasSuffix(id, "-live") {
			http.NotFound(w, r)
			return
		}
		ev := d.deadline()
		if strings.HasSuffix(id, "-live") || ev.End == "" && len(d.Codes) == 0 && d.Start != "" {
			ev = Event{ID: id, Kind: "live", Title: d.title() + "特别节目", Start: d.Start, Drop: d.ID, Game: d.Game, Method: "official", Updated: d.Updated}
		}
		respond(w, map[string]any{"title": ev.Title, "event": ev, "drop": d, "text": "", "images": []string{}})
		return
	}
	evs, e := fetchEvents(a.db, "WHERE id=?", id)
	if internal(w, e) {
		return
	}
	if len(evs) == 0 {
		http.NotFound(w, r)
		return
	}
	all, e := a.allEvents()
	if internal(w, e) {
		return
	}
	for _, item := range all {
		if item.owns(evs[0].ID) {
			evs[0] = item
			break
		}
	}
	var raw string
	var d Document
	if internal(w, a.db.QueryRow("SELECT body FROM docs WHERE id=?", evs[0].Doc).Scan(&raw)) || internal(w, json.Unmarshal([]byte(raw), &d)) {
		return
	}
	if evs[0].Kind == "version" {
		evs[0].SourceTitle = d.Title
	}
	respond(w, map[string]any{"event": evs[0].forDisplay(), "title": d.Title, "text": d.Text, "images": d.Images})
}
