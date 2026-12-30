package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var codeGames = []string{"ys", "sr", "zzz", "ww"}

type codeStatus struct {
	Enabled  bool   `json:"enabled"`
	Checked  int64  `json:"checked"`
	Success  int64  `json:"success"`
	Next     int64  `json:"next"`
	Failures int    `json:"failures"`
	Note     string `json:"note"`
	Busy     bool   `json:"busy"`
}

func (a *App) codeStatus(game string) (codeStatus, error) {
	var s codeStatus
	e := a.db.QueryRow("SELECT enabled,checked,success,next,failures,note FROM code_sources WHERE game=?", game).Scan(&s.Enabled, &s.Checked, &s.Success, &s.Next, &s.Failures, &s.Note)
	_, s.Busy = a.codeRunning.Load(game)
	return s, e
}
func codeWait(at int64, drops []codeDrop) int64 {
	wait := int64(1800)
	for _, d := range drops {
		delta := d.Anchor - at
		switch {
		case delta > 600:
			wait = min(wait, delta-600)
		case delta >= -7200:
			wait = min(wait, 60)
		case delta >= -8*3600:
			wait = min(wait, 600)
		}
	}
	return max(15, wait)
}
func (a *App) codeSync(ctx context.Context, game string, manual bool) error {
	at := now()
	status, e := a.codeStatus(game)
	if e != nil {
		return e
	}
	drops, e := loadDrops(a.db, "WHERE game=? AND anchor>=? AND json_extract(body,'$.category') IS NULL", game, at-60*daySeconds)
	if e != nil {
		return e
	}
	f := codeFetch{app: a, game: game, at: at, drops: drops}
	// An existing client announcement can be the earliest programme notice.
	events, e := fetchEvents(a.db, "WHERE json_extract(body,'$.game')=? AND json_extract(body,'$.kind')='live'", game)
	if e != nil {
		return e
	}
	for _, ev := range events {
		start, err := time.Parse(time.RFC3339, ev.Start)
		v := codeVersion(ev.Title)
		if err != nil || v == "" || start.Unix() < at-60*daySeconds || ev.Cancelled || ev.Tentative {
			continue
		}
		f.entries = append(f.entries, codeObservation{Version: v, codeSource: codeSource{Key: "event-" + ev.ID, Label: ev.Title, Start: ev.Start, At: start.Unix(), Evidence: ev.Evidence, Method: "游戏公告"}})
	}
	deadline, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if game == "ww" {
		f.kuro(deadline)
	} else if manual || !f.refreshRoom(deadline, hoyoChannels[game]) {
		f.hoyo(deadline, hoyoChannels[game])
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	n, ambiguous, e := a.saveObservations(game, f.entries, at)
	if e != nil {
		return e
	}
	drops, e = loadDrops(a.db, "WHERE game=? AND anchor>=? AND json_extract(body,'$.category') IS NULL", game, at-2*daySeconds)
	if e != nil {
		return e
	}
	wait := codeWait(at, drops)
	if deadline.Err() != nil {
		f.issue("部分请求超时，保留已核对内容")
	}
	if ambiguous > 0 {
		f.issue("存在多场同版本直播，等待明确场次")
	}
	note := fmt.Sprintf("本轮新增 %d 条", n)
	if f.successes == 0 {
		status.Failures = min(status.Failures+1, 6)
		wait = 60 << min(5, status.Failures-1)
		note = "同步失败，沿用此前记录"
	} else {
		status.Success = at
		status.Failures = 0
	}
	if f.retryAt > 0 {
		wait = max(wait, f.retryAt-at)
	}
	if len(f.issues) > 0 {
		note += " · " + strings.Join(f.issues, " · ")
	}
	_, e = a.db.Exec("UPDATE code_sources SET checked=?,success=?,next=?,failures=?,note=? WHERE game=?", at, status.Success, max(now()+15, at+wait), status.Failures, note, game)
	return e
}
func (a *App) codeLoop(ctx context.Context, game string) {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		var due bool
		e := a.db.QueryRow(`SELECT enabled AND next<=? AND NOT EXISTS(SELECT 1 FROM paused_games WHERE game=?) FROM code_sources WHERE game=?`, now(), game, game).Scan(&due)
		if e == nil && due {
			if _, loaded := a.codeRunning.LoadOrStore(game, true); !loaded {
				if err := a.codeSync(ctx, game, false); err != nil && ctx.Err() == nil {
					a.db.Exec("UPDATE code_sources SET next=?,note='同步中断，稍后重试' WHERE game=?", now()+120, game)
				}
				a.codeRunning.Delete(game)
			}
		}
		select {
		case <-ctx.Done():
			return
		case requested := <-a.codeWake[game]:
			if requested {
				if err := a.codeSync(ctx, game, true); err != nil && ctx.Err() == nil {
					a.db.Exec("UPDATE code_sources SET next=?,note='手动刷新中断' WHERE game=?", now()+120, game)
				}
				a.codeRunning.Delete(game)
			}
		case <-tick.C:
		}
	}
}
func (a *App) codeRoutes(m *http.ServeMux) {
	m.HandleFunc("PUT /api/v1/admin/games/{game}/rewards", a.controlRewards)
	m.HandleFunc("POST /api/v1/admin/games/{game}/rewards/sync", a.controlRewards)
	m.HandleFunc("GET /api/v1/code-drops", a.codeList)
	m.HandleFunc("GET /api/v1/code-drops/{id}", a.codeList)
	m.HandleFunc("GET /api/v1/admin/code-drops", a.codeList)
	m.HandleFunc("PUT /api/v1/admin/games/{game}/codes", a.controlCodes)
	m.HandleFunc("POST /api/v1/admin/games/{game}/codes/sync", a.controlCodes)
	m.HandleFunc("PUT /api/v1/me/code-marks/{id}", a.markCode)
}
func (a *App) controlCodes(w http.ResponseWriter, r *http.Request) {
	game := r.PathValue("game")
	if !supportsCodes(game) {
		http.NotFound(w, r)
		return
	}
	if r.Method == "PUT" {
		var p struct {
			Enabled *bool `json:"enabled"`
		}
		if !read(w, r, &p) {
			return
		}
		if p.Enabled == nil {
			fail(w, 400, "请指定来源状态")
			return
		}
		if _, e := a.db.Exec("UPDATE code_sources SET enabled=?,next=0 WHERE game=?", *p.Enabled, game); internal(w, e) {
			return
		}
	} else {
		if _, loaded := a.codeRunning.LoadOrStore(game, true); loaded {
			fail(w, 409, "兑换码正在同步")
			return
		}
		a.codeWake[game] <- true
	}
	respond(w, true)
}
func (a *App) codeList(w http.ResponseWriter, r *http.Request) {
	game := r.URL.Query().Get("game")
	id := r.PathValue("id")
	if game != "" && findGame(game).ID == "" {
		http.NotFound(w, r)
		return
	}
	if id != "" {
		list, e := publicDropByID(a.db, id)
		if internal(w, e) {
			return
		}
		if len(list) == 0 {
			http.NotFound(w, r)
			return
		}
		s, _ := a.codeStatus(list[0].Game)
		if list[0].Category == "" {
			list[0].Checked = s.Success
		}
		respond(w, list[0].publicAt(now()))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
		if game == "" {
			fail(w, 400, "请选择游戏")
			return
		}
		clause := "WHERE game=?"
		switch r.URL.Query().Get("group") {
		case "rewards":
			clause += " AND json_extract(body,'$.category') IS NOT NULL"
		case "live":
			clause += " AND json_extract(body,'$.category') IS NULL"
		}
		list, e := loadDrops(a.db, clause, game)
		if internal(w, e) {
			return
		}
		rows, e := a.db.Query(`SELECT h.campaign,h.at,h.revision,h.note,h.body FROM code_history h WHERE h.campaign IN (SELECT id FROM code_drops `+clause+`) ORDER BY h.id DESC LIMIT 50`, game)
		if internal(w, e) {
			return
		}
		defer rows.Close()
		history := []map[string]any{}
		for rows.Next() {
			var key, note, raw string
			var at, rev int64
			if internal(w, rows.Scan(&key, &at, &rev, &note, &raw)) {
				return
			}
			history = append(history, map[string]any{"drop": key, "at": at, "revision": rev, "note": note, "body": raw})
		}
		if internal(w, rows.Err()) {
			return
		}
		respond(w, map[string]any{"items": list, "history": history})
		return
	}
	drops, e := recentDrops(a.db, now())
	if internal(w, e) {
		return
	}
	selected := []codeDrop{}
	checked := map[string]int64{}
	for _, g := range codeGames {
		s, _ := a.codeStatus(g)
		checked[g] = s.Success
	}
	for _, d := range drops {
		if game == "" || game == d.Game {
			if d.Category == "" {
				d.Checked = checked[d.Game]
			}
			selected = append(selected, d)
		}
	}
	respond(w, selected)
}
func (a *App) markCode(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var m struct {
		Done *bool `json:"done"`
	}
	if !read(w, r, &m) {
		return
	}
	if m.Done == nil {
		fail(w, 400, "请指定兑换状态")
		return
	}
	id := r.PathValue("id")
	var found int
	err := a.db.QueryRow(`SELECT 1 FROM code_drops d,json_each(d.body,'$.codes') c WHERE json_extract(c.value,'$.id')=? AND coalesce(json_extract(c.value,'$.released'),0)<=? LIMIT 1`, id, now()).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if internal(w, err) {
		return
	}
	if *m.Done {
		_, err = a.db.Exec("INSERT OR IGNORE INTO code_marks VALUES(?,?)", uid, id)
	} else {
		_, err = a.db.Exec("DELETE FROM code_marks WHERE uid=? AND code=?", uid, id)
	}
	if !internal(w, err) {
		respond(w, true)
	}
}
