package main

import (
	"crypto/ecdh"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

type Rule struct {
	Permanent *codeRule         `json:"permanent,omitempty"`
	Welfare   *codeRule         `json:"welfare,omitempty"`
	Tasks     map[string]string `json:"tasks,omitempty"`
	Codes     *codeRule         `json:"codes,omitempty"`
	Types     []string          `json:"types"`
	Before    int               `json:"before"`
	Last      int               `json:"last"`
}
type Prefs struct {
	Routine        routineSettings     `json:"routine"`
	DropRules      map[string]codeRule `json:"dropRules,omitempty"`
	redeemed       map[string]bool
	Games          map[string]Rule `json:"games"`
	Overrides      map[string]bool `json:"overrides"`
	Muted          map[string]bool `json:"muted,omitempty"`
	Email          bool            `json:"email"`
	MuteChanges    bool            `json:"muteChanges,omitempty"`
	Completed      map[string]bool `json:"completed,omitempty"`
	CalendarMode   string          `json:"calendarMode,omitempty"`
	CalendarAlarms bool            `json:"calendarAlarms,omitempty"`
}

func (p Prefs) completed(ev Event) bool {
	return p.redeemed[ev.ID] || p.Completed[ev.ID] || slices.ContainsFunc(ev.Aliases, func(id string) bool { return p.Completed[id] })
}

// Unlike a negative override, muting keeps the event on both calendars.
func (p Prefs) muted(ev Event) bool {
	return p.Muted[ev.ID] || slices.ContainsFunc(ev.Aliases, func(id string) bool { return p.Muted[id] })
}

func defaultEventRule() Rule {
	return Rule{Types: []string{}, Before: 60, Last: 1440}
}

func (p Prefs) match(ev Event) (Rule, bool) {
	rule, sub := p.Games[ev.Game]
	if ev.Kind == "code" {
		r := p.categoryPrefs(ev.Game, ev.Drop, ev.CodeCategory)
		minutes := 0
		if r.Deadline {
			minutes = 60
		}
		return Rule{Last: minutes}, r.Calendar
	}
	if ev.Tentative {
		return rule, false
	}
	if !sub {
		rule = defaultEventRule()
	}
	if p.muted(ev) {
		rule.Before, rule.Last = 0, 0
	}
	for _, id := range append([]string{ev.ID}, ev.Aliases...) {
		if v, set := p.Overrides[id]; set {
			return rule, v
		}
	}
	return rule, sub && slices.Contains(rule.Types, ev.Kind)
}
func (p Prefs) valid() bool {
	if !slices.Contains([]string{"", "full", "both", "start", "end"}, p.CalendarMode) || len(p.Completed) > 1000 || len(p.Muted) > 1000 || len(p.Overrides) > 500 || len(p.Games) > len(games) {
		return false
	}
	if !p.Routine.valid() || len(p.DropRules) > 300 {
		return false
	}
	for id, r := range p.DropRules {
		parts := dropIDPattern.FindStringSubmatch(id)
		if parts == nil || !supportsCodes(parts[1]) || !r.valid() {
			return false
		}
	}
	for id, g := range p.Games {
		if g.Codes != nil && (!supportsCodes(id) || !g.Codes.valid()) {
			return false
		}
		if !g.Permanent.validReward(permanent) || !g.Welfare.validReward(welfare) {
			return false
		}
		if !validTasks(g.Tasks) || findGame(id).ID == "" || (len(g.Types) == 0 && len(g.Tasks) == 0 && !g.hasCodes()) || len(g.Types) > 4 || !slices.Contains(startOffsets, g.Before) || !slices.Contains(endOffsets, g.Last) {
			return false
		}
		for _, k := range g.Types {
			if !validKind(k) {
				return false
			}
		}
	}
	return true
}
func (a *App) subscriptionRoutes(m *http.ServeMux) {
	m.HandleFunc("PUT /api/v1/me/subscriptions", a.savePrefs)
	m.HandleFunc("GET /api/v1/me/changes", a.listChanges)
	m.HandleFunc("PUT /api/v1/me/changes", a.markChanges)
	m.HandleFunc("POST /api/v1/me/push", a.push)
	m.HandleFunc("DELETE /api/v1/me/push", a.unpush)
	m.HandleFunc("PUT /api/v1/me/calendars", a.calendar)
	m.HandleFunc("POST /api/v1/me/calendars", a.calendar)
	m.HandleFunc("DELETE /api/v1/me/calendars", a.calendar)
	m.HandleFunc("GET /cal/{id}", a.ics)
}
func (a *App) me(w http.ResponseWriter, r *http.Request) {
	id := a.uid(r)
	res := map[string]any{"smtp": a.smtp.Load().Enabled, "vapid": a.vapidPub, "id": id}
	if id != "" {
		var raw, email, calendar string
		var revision, push int
		var paused, assistantConnected, otherPush bool
		e := a.db.QueryRow(`SELECT coalesce(email,''),prefs,rev,coalesce(calendar,''),
		EXISTS(SELECT 1 FROM active_devices WHERE uid=? AND session=?),
		EXISTS(SELECT 1 FROM active_devices WHERE uid=accounts.id AND session<>?),
		EXISTS(SELECT 1 FROM paused_notifications WHERE uid=accounts.id),
		EXISTS(SELECT 1 FROM assistant_grants WHERE uid=accounts.id AND audience=? AND connected=1 AND expires>?)
		FROM accounts WHERE id=?`, id, signed(r, "session"), signed(r, "session"), a.origin+"/mcp", now(), id).
			Scan(&email, &raw, &revision, &calendar, &push, &otherPush, &paused, &assistantConnected)
		if internal(w, e) {
			return
		}
		marks, e := a.codeMarks(id)
		if internal(w, e) {
			return
		}
		res["codeMarks"] = marks
		res["email"] = email
		res["push"] = push > 0
		res["otherPush"] = otherPush
		res["notificationsPaused"] = paused
		res["assistantConnected"] = assistantConnected
		res["revision"] = revision
		res["prefs"] = json.RawMessage(raw)
		if calendar != "" {
			address, err := a.calendarAddress(calendar)
			if internal(w, err) {
				return
			}
			res["calendar"] = address
		}
		keys := []map[string]any{}
		rows, e := a.db.Query("SELECT id,created FROM passkeys WHERE uid=? ORDER BY created", id)
		if internal(w, e) {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			var created int64
			if internal(w, rows.Scan(&key, &created)) {
				return
			}
			keys = append(keys, map[string]any{"id": key, "created": created})
		}
		if internal(w, rows.Err()) {
			return
		}
		res["keys"] = keys
	}
	respond(w, res)
}
func (a *App) savePrefs(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var req struct {
		Prefs          Prefs
		Revision       int
		EnsureCalendar bool
	}
	if !read(w, r, &req) {
		return
	}
	if !req.Prefs.valid() || !a.availableTasks(uid, req.Prefs) {
		fail(w, 400, "请检查订阅参数，单项提醒最多 500 条，完成标记最多 1000 条")
		return
	}
	for id, rule := range req.Prefs.Games {
		if rule.Types == nil {
			rule.Types = []string{}
			req.Prefs.Games[id] = rule
		}
	}
	if req.Prefs.Email && !a.smtp.Load().Enabled {
		// An outage must not prevent editing unrelated preferences.
		var alreadyEnabled bool
		if internal(w, a.db.QueryRow("SELECT coalesce(json_extract(prefs,'$.email'),0) FROM accounts WHERE id=?", uid).Scan(&alreadyEnabled)) {
			return
		}
		if !alreadyEnabled {
			fail(w, 400, "尚未配置邮件服务")
			return
		}
	}
	// Create the feed and save preferences in the same revision check. An
	// existing feed, including one created by another tab, must keep its URL.
	var candidate any
	if req.EnsureCalendar {
		candidate = a.newCalendar()
	}
	var calendar string
	var revision int
	e := a.db.QueryRow(`UPDATE accounts SET prefs=?,rev=rev+1,calendar=coalesce(calendar,?)
		WHERE id=? AND rev=? AND (?=0 OR email IS NOT NULL)
		RETURNING rev,coalesce(calendar,'')`, pack(req.Prefs), candidate, uid, req.Revision, req.Prefs.Email).Scan(&revision, &calendar)
	if e == sql.ErrNoRows {
		fail(w, 409, "账号设置已更改，请核对后重新保存")
		return
	}
	if internal(w, e) {
		return
	}
	address, err := a.calendarAddress(calendar)
	if !internal(w, err) {
		respond(w, map[string]any{"revision": revision, "calendar": address})
	}
}

const maxPushDevices = 10

// Accept only push services, including when reading previously saved endpoints.
// Additional operator-approved services are exact hosts, never user patterns.
func (a *App) validPushEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > 4096 || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Host != u.Hostname() || strings.Contains(endpoint, "#") {
		return false
	}
	host := strings.ToLower(u.Host)
	if host == "fcm.googleapis.com" || host == "updates.push.services.mozilla.com" || slices.Contains(a.extraPushHosts, host) {
		return true
	}
	return strings.HasSuffix(host, ".push.apple.com") || strings.HasSuffix(host, ".notify.windows.com")
}

func (a *App) push(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var sub webpush.Subscription
	if !read(w, r, &sub) {
		return
	}
	auth, e1 := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.Keys.Auth, "="))
	pk, e2 := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.Keys.P256dh, "="))
	_, e3 := ecdh.P256().NewPublicKey(pk)
	if !a.validPushEndpoint(sub.Endpoint) || e1 != nil || len(auth) != 16 || e2 != nil || e3 != nil {
		fail(w, 400, "无效或暂不支持的浏览器推送地址")
		return
	}
	if !authFailed(w, a.saveDevice(uid, signed(r, "session"), sub)) {
		respond(w, true)
	}
}

func (a *App) saveDevice(uid, session string, sub webpush.Subscription) error {
	t, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer t.Rollback()
	id := digest(sub.Endpoint)
	var count int
	// Replacing this browser or moving the same endpoint doesn't add a device.
	if err = t.QueryRow("SELECT count(*) FROM active_devices WHERE uid=? AND session<>? AND id<>?", uid, session, id).Scan(&count); err != nil {
		return err
	}
	if count >= maxPushDevices {
		return authFailure{409, "已达推送设备上限，请先在其他设备关闭推送"}
	}
	// The session may have expired or been revoked while the body was read.
	res, err := t.Exec(`INSERT OR REPLACE INTO devices(id,uid,body,session,created)
	 SELECT ?,uid,?,id,unixepoch() FROM sessions WHERE id=? AND uid=? AND expires>unixepoch()`, id, a.seal(pack(sub)), session, uid)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return authFailure{401, "请重新登录后再继续"}
	}
	return t.Commit()
}

func (a *App) unpush(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	_, e := a.db.Exec("DELETE FROM devices WHERE uid=? AND session=?", uid, signed(r, "session"))
	if !internal(w, e) {
		respond(w, true)
	}
}
func (a *App) newCalendar() string {
	raw := token()
	return digest(raw) + "." + a.seal(raw)
}
func (a *App) calendarAddress(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	_, encrypted, _ := strings.Cut(value, ".")
	raw, err := a.unseal(encrypted)
	if err != nil {
		return "", err
	}
	return a.origin + "/cal/" + raw + ".ics", nil
}
func (a *App) calendar(w http.ResponseWriter, r *http.Request) {
	id := a.require(w, r)
	if id == "" {
		return
	}
	var value any
	if r.Method != "DELETE" {
		value = a.newCalendar()
	}
	var calendar string
	err := a.db.QueryRow(`UPDATE accounts SET calendar=CASE WHEN ? THEN coalesce(calendar,?) ELSE ? END
		WHERE id=? RETURNING coalesce(calendar,'')`, r.Method == "PUT", value, value, id).Scan(&calendar)
	if internal(w, err) {
		return
	}
	address, err := a.calendarAddress(calendar)
	if !internal(w, err) {
		respond(w, map[string]string{"calendar": address})
	}
}
func esc(s string) string {
	return strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\r", "", "\n", "\\n").Replace(s)
}
func line(b *strings.Builder, s string) {
	n := 0
	for _, r := range s {
		size := len(string(r))
		if n+size > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += size
	}
	b.WriteString("\r\n")
}
func utc(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
func calendarBody(events []Event, p Prefs, origin string) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Gentian//Game Events//ZH\r\nCALSCALE:GREGORIAN\r\nX-WR-CALNAME:Gentian\r\n")
	for _, ev := range events {
		rule, ok := p.match(ev)
		if !ok {
			continue
		}
		start, se := time.Parse(time.RFC3339, ev.Start)
		end, ee := time.Parse(time.RFC3339, ev.End)
		full := p.CalendarMode == "" || p.CalendarMode == "full"
		label := findGame(ev.Game).Name + " · " + scheduleTitle(ev.Kind, ev.Title)
		// Date-only evidence is represented as a transparent all-day event,
		// never midnight in a guessed time zone. DTEND is exclusive for VALUE=DATE.
		day := func(uid, suffix, raw, last string) {
			from, err := time.Parse(time.DateOnly, raw)
			if err != nil {
				return
			}
			until, err := time.Parse(time.DateOnly, last)
			if err != nil || until.Before(from) {
				until = from
			}
			line(&b, "BEGIN:VEVENT")
			line(&b, "UID:"+uid+"@gentian")
			line(&b, "DTSTAMP:"+utc(time.Unix(ev.Updated, 0)))
			line(&b, fmt.Sprintf("SEQUENCE:%d", ev.Sequence))
			line(&b, "DTSTART;VALUE=DATE:"+from.Format("20060102"))
			line(&b, "DTEND;VALUE=DATE:"+until.AddDate(0, 0, 1).Format("20060102"))
			line(&b, "TRANSP:TRANSPARENT")
			line(&b, "SUMMARY:"+esc(label+suffix))
			line(&b, "DESCRIPTION:"+esc(ev.Summary))
			line(&b, "URL:"+origin+"/?event="+ev.ID)
			if ev.Cancelled {
				line(&b, "STATUS:CANCELLED")
			}
			line(&b, "END:VEVENT")
		}
		if full && se != nil && ee != nil {
			if ev.Start != "" {
				day(ev.ID, "", ev.Start, ev.End)
			} else {
				day(ev.ID, " · 截止", ev.End, "")
			}
			continue
		}
		if se != nil && p.CalendarMode != "end" {
			day(ev.ID+"-start", " · 开始", ev.Start, "")
		}
		if ee != nil && p.CalendarMode != "start" && (ev.Start != ev.End || p.CalendarMode == "end") {
			day(ev.ID+"-end", " · 截止", ev.End, "")
		}
		emit := func(uid, suffix string, from, to time.Time, before, last int) {
			title := label + suffix
			line(&b, "BEGIN:VEVENT")
			line(&b, "UID:"+uid+"@gentian")
			line(&b, "DTSTAMP:"+utc(time.Unix(ev.Updated, 0)))
			line(&b, fmt.Sprintf("SEQUENCE:%d", ev.Sequence))
			line(&b, "DTSTART:"+utc(from))
			if to.After(from) {
				line(&b, "DTEND:"+utc(to))
			}
			line(&b, "SUMMARY:"+esc(title))
			line(&b, "DESCRIPTION:"+esc(ev.Summary))
			line(&b, "URL:"+origin+"/?event="+ev.ID)
			if ev.Cancelled {
				line(&b, "STATUS:CANCELLED")
			} else if p.CalendarAlarms && !p.completed(ev) {
				alarm := func(mins int, edge string) {
					if mins <= 0 {
						return
					}
					line(&b, "BEGIN:VALARM")
					line(&b, "ACTION:DISPLAY")
					line(&b, fmt.Sprintf("TRIGGER;RELATED=%s:-PT%dM", edge, mins))
					line(&b, "DESCRIPTION:"+esc(title))
					line(&b, "END:VALARM")
				}
				alarm(before, "START")
				if to.After(from) {
					alarm(last, "END")
				}
			}
			line(&b, "END:VEVENT")
		}
		if full {
			if se == nil {
				emit(ev.ID, "", start, end, rule.Before, rule.Last)
			} else if ee == nil {
				emit(ev.ID, " · 截止", end, time.Time{}, rule.Last, 0)
			}
		} else {
			if se == nil && p.CalendarMode != "end" {
				emit(ev.ID+"-start", " · 开始", start, time.Time{}, rule.Before, 0)
			}
			if ee == nil && p.CalendarMode != "start" && (se != nil || !end.Equal(start)) {
				emit(ev.ID+"-end", " · 截止", end, time.Time{}, rule.Last, 0)
			}
		}
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}
func (a *App) ics(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutSuffix(r.PathValue("id"), ".ics")
	if !ok || len(id) != 43 {
		http.NotFound(w, r)
		return
	}
	var raw, uid string
	var prefs Prefs
	if a.db.QueryRow("SELECT id,prefs FROM accounts WHERE calendar IS NOT NULL AND substr(calendar,1,64)=?", digest(id)).Scan(&uid, &raw) != nil || json.Unmarshal([]byte(raw), &prefs) != nil {
		http.NotFound(w, r)
		return
	}
	events, err := reviewedSchedules(a.db)
	if internal(w, err) {
		return
	}
	marks, err := a.codeMarks(uid)
	if internal(w, err) {
		return
	}
	drops, err := recentDrops(a.db, now())
	if internal(w, err) {
		return
	}
	prefs.redeemed = map[string]bool{}
	for _, d := range drops {
		prefs.redeemed[d.ID] = !slices.ContainsFunc(d.Codes, func(c giftCode) bool { return !c.Revoked && !marks[c.ID] })
	}
	body := calendarBody(projectDrops(events, drops), prefs, a.origin)
	if prefs.Routine.Calendar {
		entries, err := a.taskCalendar(uid, prefs, time.Now())
		if internal(w, err) {
			return
		}
		body = strings.TrimSuffix(body, "END:VCALENDAR\r\n") + entries + "END:VCALENDAR\r\n"
	}
	hash := sha256.Sum256([]byte(body))
	tag := "\"" + hex.EncodeToString(hash[:]) + "\""
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "private, no-cache")
	// A conditional GET is a successful sync even if the feed is unchanged.
	if r.Method == http.MethodGet {
		a.calendarAccess(uid)
	}
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	fmt.Fprint(w, body)
}
