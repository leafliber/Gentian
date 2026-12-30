package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

func (a *App) managementRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/admin/docs", a.adminDocs)
	m.HandleFunc("GET /api/v1/admin/docs/{id}", a.adminDocument)
	m.HandleFunc("GET /api/v1/admin/docs/{id}/revisions", a.adminRevisions)
	m.HandleFunc("POST /api/v1/admin/docs/{id}/reparse", a.reparse)
	m.HandleFunc("PUT /api/v1/admin/games/{game}", a.setGame)
	m.HandleFunc("POST /api/v1/admin/games/{game}/sync", a.syncOne)
	m.HandleFunc("POST /api/v1/admin/games/{game}/art/refresh", a.refreshArt)
	m.HandleFunc("PUT /api/v1/admin/games/{game}/art/{slot}", a.uploadArt)
	m.HandleFunc("DELETE /api/v1/admin/games/{game}/art/{slot}", a.resetArt)
	m.HandleFunc("GET /api/v1/admin/users", a.adminUsers)
	m.HandleFunc("PUT /api/v1/admin/users/{id}/notifications", a.setNotifications)
}

type pageFilter struct {
	page, size int
	search     string
}

func filters(r *http.Request) pageFilter {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("page"))
	return pageFilter{min(1000000, max(1, n)), 15, cut(strings.TrimSpace(q.Get("q")), 128)}
}

func (p pageFilter) respond(w http.ResponseWriter, items any, total int) {
	respond(w, map[string]any{"total": total, "page": p.page, "size": p.size, "items": items})
}

type docSummary struct {
	ID       string `json:"id"`
	Game     string `json:"game"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Note     string `json:"note"`
	Priority int    `json:"priority"`
	At       int64  `json:"at"`
	Retry    int64  `json:"retry"`
	Seen     int64  `json:"seen"`
	Attempts int    `json:"attempts"`
	Events   int    `json:"events"`
	Revision int    `json:"revision"`
}

const docColumns = `SELECT id,game,json_extract(body,'$.Title'),state,note,priority,updated,retry,seen,attempts,
 (SELECT count(*) FROM events WHERE doc=docs.id),
 (SELECT max(rev) FROM doc_revisions WHERE doc=docs.id) FROM docs `

func readSummaries(q queryer, where string, args ...any) ([]docSummary, error) {
	rows, e := q.Query(docColumns+where+" ORDER BY updated DESC,id LIMIT ? OFFSET ?", args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []docSummary{}
	for rows.Next() {
		var d docSummary
		if e = rows.Scan(&d.ID, &d.Game, &d.Title, &d.State, &d.Note, &d.Priority, &d.At, &d.Retry, &d.Seen, &d.Attempts, &d.Events, &d.Revision); e != nil {
			return nil, e
		}
		list = append(list, d)
	}
	return list, rows.Err()
}
func (a *App) adminDocs(w http.ResponseWriter, r *http.Request) {
	p := filters(r)
	q := r.URL.Query()
	clause := "WHERE 1=1"
	var args []any
	if g := q.Get("game"); g != "" {
		clause += " AND game=?"
		args = append(args, g)
	}
	if s := q.Get("state"); s != "" {
		clause += " AND state=?"
		args = append(args, s)
	}
	if q.Get("recent") == "1" {
		clause += " AND seen>?"
		args = append(args, now()-86400*7)
	}
	if q.Get("edited") == "1" {
		clause += " AND EXISTS(SELECT 1 FROM doc_revisions WHERE doc=docs.id AND rev>1)"
	}
	if p.search != "" {
		clause += ` AND (instr(lower(id), lower(?)) OR instr(lower(json_extract(body,'$.Title')),lower(?)) OR instr(lower(json_extract(body,'$.Text')),lower(?)))`
		args = append(args, p.search, p.search, p.search)
	}
	var total int
	if internal(w, a.db.QueryRow("SELECT count(*) FROM docs "+clause, args...).Scan(&total)) {
		return
	}
	items, e := readSummaries(a.db, clause, append(args, p.size, (p.page-1)*p.size)...)
	if !internal(w, e) {
		p.respond(w, items, total)
	}
}

type historyItem struct {
	ID    int64           `json:"id"`
	At    int64           `json:"at"`
	State string          `json:"state"`
	Note  string          `json:"note"`
	Retry int64           `json:"retry"`
	Trace json.RawMessage `json:"trace"`
}

func (a *App) adminDocument(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tx, e := a.db.Begin()
	if internal(w, e) {
		return
	}
	defer tx.Rollback()
	info, e := readSummaries(tx, "WHERE id=?", id, 1, 0)
	if internal(w, e) {
		return
	}
	if len(info) == 0 {
		fail(w, 404, "没有找到这条公告")
		return
	}
	var raw, original, originalTitle string
	var d Document
	e = tx.QueryRow(`SELECT body,original_content,original_title FROM doc_revisions WHERE doc=? ORDER BY rev DESC LIMIT 1`, id).Scan(&raw, &original, &originalTitle)
	if internal(w, e) || internal(w, json.Unmarshal([]byte(raw), &d)) {
		return
	}
	var scan string
	e = tx.QueryRow(`SELECT json_object('method',method,'checked',checked,'rules',json(rules)) FROM cycle_scans s JOIN docs d ON d.id=s.doc AND d.hash=s.hash WHERE s.doc=?`, id).Scan(&scan)
	if e == sql.ErrNoRows {
		scan = "null"
	} else if internal(w, e) {
		return
	}
	events, e := fetchEvents(tx, "WHERE doc=? ORDER BY id", id)
	if internal(w, e) {
		return
	}
	published, e := reviewedSchedules(tx)
	if internal(w, e) {
		return
	}
	var codeDrops []codeDrop
	if supportsCodes(d.Game) && slices.ContainsFunc(events, func(ev Event) bool { return ev.Kind == "live" }) {
		candidates, err := loadDrops(tx, "WHERE game=?", d.Game)
		if internal(w, err) {
			return
		}
		for _, dr := range candidates {
			if slices.ContainsFunc(events, dr.matches) {
				codeDrops = append(codeDrops, dr)
			}
		}
	}
	effective := map[string]Event{}
	for _, ev := range events {
		for _, shown := range published {
			if shown.owns(ev.ID) && (ev.ID != shown.ID || shown.ReviewNote != "" || len(shown.Checks) > 0 || shown.Title != ev.Title) {
				effective[ev.ID] = shown
				break
			}
		}
	}
	p := filters(r)
	var total int
	if internal(w, tx.QueryRow("SELECT count(*) FROM doc_history WHERE doc=?", id).Scan(&total)) {
		return
	}
	rows, e := tx.Query("SELECT id,at,state,note,retry,coalesce(trace,'null') FROM doc_history WHERE doc=? ORDER BY id DESC LIMIT ? OFFSET ?", id, p.size, (p.page-1)*p.size)
	if internal(w, e) {
		return
	}
	defer rows.Close()
	logs := []historyItem{}
	for rows.Next() {
		var l historyItem
		var trace string
		if internal(w, rows.Scan(&l.ID, &l.At, &l.State, &l.Note, &l.Retry, &trace)) {
			return
		}
		l.Trace = json.RawMessage(trace)
		logs = append(logs, l)
	}
	if internal(w, rows.Err()) || internal(w, tx.Commit()) {
		return
	}
	respond(w, map[string]any{"cycles": json.RawMessage(scan), "info": info[0], "codeDrops": codeDrops, "text": d.Text, "original": original, "originalTitle": originalTitle, "cover": d.Cover, "images": d.Images, "reference": d.Reference, "events": events, "effective": effective, "logs": logs, "page": p.page, "size": p.size, "total": total})
}

func (a *App) reparse(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, e := a.db.Begin()
	if internal(w, e) {
		return
	}
	defer t.Rollback()
	var state string
	var requested int64
	e = t.QueryRow("SELECT state,coalesce(requested,0) FROM docs LEFT JOIN manual_jobs ON doc=id WHERE id=?", id).Scan(&state, &requested)
	if errors.Is(e, sql.ErrNoRows) {
		fail(w, 404, "没有找到这条公告")
		return
	}
	if internal(w, e) {
		return
	}
	at := now()
	if state == "processing" || state == "queued" && requested > at-86400*7 {
		fail(w, 409, "这条公告已在重新解析，请稍候")
		return
	}
	_, e = t.Exec("INSERT OR REPLACE INTO manual_jobs(doc,requested) VALUES(?,?)", id, at)
	if internal(w, e) {
		return
	}
	if _, e = t.Exec("DELETE FROM poster_pages WHERE doc=?", id); internal(w, e) {
		return
	}
	if _, e = t.Exec("UPDATE cycle_scans SET config=-1 WHERE doc=?", id); internal(w, e) {
		return
	}
	const message = "管理员请求重新解析"
	_, e = t.Exec("UPDATE docs SET state='queued',updated=?,attempts=0,retry=0,note=? WHERE id=?", at, message, id)
	if internal(w, e) || internal(w, t.Commit()) {
		return
	}
	notify(a.parse)
	respond(w, true)
}

type pauseChange struct {
	Paused *bool `json:"paused"`
}

func pauseValue(w http.ResponseWriter, r *http.Request) (bool, bool) {
	var req pauseChange
	if !read(w, r, &req) {
		return false, false
	}
	if req.Paused == nil {
		fail(w, 400, "请提供暂停状态")
		return false, false
	}
	return *req.Paused, true
}
func (a *App) setGame(w http.ResponseWriter, r *http.Request) {
	g := findGame(r.PathValue("game"))
	if g.ID == "" {
		fail(w, 404, "未接入此游戏")
		return
	}
	paused, ok := pauseValue(w, r)
	if !ok {
		return
	}
	query := "DELETE FROM paused_games WHERE game=?"
	if paused {
		query = "INSERT OR IGNORE INTO paused_games VALUES(?)"
	}
	_, e := a.db.Exec(query, g.ID)
	if internal(w, e) {
		return
	}
	if !paused {
		select {
		case a.syncGame <- g.ID:
		default:
		}
	}
	respond(w, true)
}
func (a *App) syncOne(w http.ResponseWriter, r *http.Request) {
	g := findGame(r.PathValue("game"))
	if g.ID == "" {
		fail(w, 404, "未接入此游戏")
		return
	}
	select {
	case a.syncGame <- g.ID:
		respond(w, true)
	default:
		fail(w, 409, "已有采集任务排队，请稍后重试")
	}
}

type userRow struct {
	userActivity
	ID          string `json:"id"`
	Email       string `json:"email"`
	Created     int64  `json:"created"`
	Prefs       Prefs  `json:"prefs"`
	Keys        int    `json:"keys"`
	Devices     int    `json:"devices"`
	Calendar    bool   `json:"calendar"`
	LastSession int64  `json:"lastSession"`
	Paused      bool   `json:"paused"`
}

func (a *App) adminUsers(w http.ResponseWriter, r *http.Request) {
	p := filters(r)
	q := r.URL.Query()
	activity := q.Get("activity")
	counts := map[string]int{"week": 0, "month": 0, "service": 0, "quiet": 0, "inactive": 0, "observing": 0}
	if _, ok := counts[activity]; activity != "" && !ok {
		fail(w, 400, "请选择有效的活跃状态")
		return
	}
	var minIdleDays uint32
	if raw := q.Get("minIdleDays"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			fail(w, 400, "未活跃天数应为正整数")
			return
		}
		minIdleDays = uint32(n)
	}
	at := now()
	clause := " FROM accounts a JOIN activity t ON t.uid=a.id WHERE 1=1"
	args := activityCutoffs(at)
	if p.search != "" {
		clause += " AND (instr(lower(a.id),lower(?)) OR lower(a.email)=lower(?))"
		args = append(args, p.search, p.search)
	}
	switch q.Get("channel") {
	case "email":
		clause += " AND json_extract(prefs,'$.email')=1"
	case "calendar":
		clause += " AND calendar IS NOT NULL"
	case "push":
		clause += " AND EXISTS(SELECT 1 FROM active_devices WHERE uid=a.id)"
	case "paused":
		clause += " AND a.id IN (SELECT uid FROM paused_notifications)"
	}
	// Keep the distribution and page in one snapshot. Counts reflect search
	// and channel filters, before selecting a single activity band.
	tx, e := a.db.Begin()
	if internal(w, e) {
		return
	}
	defer tx.Rollback()
	total, e := countActivity(tx, clause, args, counts)
	if internal(w, e) {
		return
	}
	if activity != "" {
		clause += " AND t.band=?"
		args = append(args, activity)
		total = counts[activity]
	}
	if minIdleDays > 0 {
		clause += " AND t.idle_since<=?"
		args = append(args, idleCutoff(at, minIdleDays))
		if internal(w, tx.QueryRow(activityGroups+"SELECT count(*)"+clause, args...).Scan(&total)) {
			return
		}
	}
	rows, e := tx.Query(activityGroups+`SELECT a.id,coalesce(a.email,''),a.created,a.prefs,a.calendar IS NOT NULL,
 (SELECT count(*) FROM passkeys WHERE uid=a.id),(SELECT count(*) FROM active_devices WHERE uid=a.id),
 coalesce((SELECT max(created) FROM sessions WHERE uid=a.id AND expires>unixepoch()),0),
 EXISTS(SELECT 1 FROM paused_notifications WHERE uid=a.id),
 t.band,t.observed_since,t.last_login,t.last_active,t.last_calendar,t.last_assistant,t.idle_since`+
		clause+" ORDER BY a.created DESC,a.id LIMIT ? OFFSET ?", append(args, p.size, (p.page-1)*p.size)...)
	if internal(w, e) {
		return
	}
	defer rows.Close()
	list := []userRow{}
	for rows.Next() {
		var u userRow
		var raw string
		var idleSince int64
		if internal(w, rows.Scan(&u.ID, &u.Email, &u.Created, &raw, &u.Calendar, &u.Keys, &u.Devices, &u.LastSession, &u.Paused,
			&u.Activity, &u.ObservedSince, &u.LastLogin, &u.LastActive, &u.LastCalendar, &u.LastAssistant, &idleSince)) || internal(w, json.Unmarshal([]byte(raw), &u.Prefs)) {
			return
		}
		u.IdleDays = max(0, at-idleSince) / 86400
		if u.Email != "" {
			prefix, domain, _ := strings.Cut(u.Email, "@")
			u.Email = cut(prefix, 1) + "***@" + domain
		}
		list = append(list, u)
	}
	if !internal(w, rows.Err()) && !internal(w, tx.Commit()) {
		respond(w, map[string]any{"total": total, "page": p.page, "size": p.size, "items": list, "activityCounts": counts})
	}
}

func (a *App) setNotifications(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("id")
	paused, ok := pauseValue(w, r)
	if !ok {
		return
	}
	var exists bool
	if internal(w, a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM accounts WHERE id=?)", uid).Scan(&exists)) {
		return
	}
	if !exists {
		fail(w, 404, "找不到此订阅账号")
		return
	}
	query := "DELETE FROM paused_notifications WHERE uid=?"
	if paused {
		query = "INSERT OR IGNORE INTO paused_notifications VALUES(?)"
	}
	_, e := a.db.Exec(query, uid)
	if !internal(w, e) {
		respond(w, true)
	}
}
