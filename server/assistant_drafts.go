package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Allow one targeted edit. There is deliberately no endpoint for an assistant
// to replace preferences, attach a destination or confirm its own proposal.
type subscriptionEdit struct {
	Category string `json:"category,omitempty" jsonschema:"For kind=code: live (default), permanent or welfare. Only live supports drop and first. Permanent only allows new-code reminders."`
	Game     string `json:"game" jsonschema:"Game ID from list_subscriptions"`
	Drop     string `json:"drop,omitempty" jsonschema:"Only for kind=code. A single broadcast ID from list_codes. Omit for the whole game."`
	Mode     string `json:"mode,omitempty" jsonschema:"For code: first, each, or off (deadline or calendar only)"`
	Deadline *bool  `json:"deadline,omitempty" jsonschema:"For code: remind one hour before a confirmed deadline"`
	Calendar *bool  `json:"calendar,omitempty" jsonschema:"For code: include the deadline on the subscription calendar"`
	Task     string `json:"task,omitempty" jsonschema:"Task ID, e.g. daily or weekly"`
	Kind     string `json:"kind,omitempty" jsonschema:"Alternatively one of event, banner, version, live or code"`
	Enable   *bool  `json:"enable" jsonschema:"Subscribe (true) or unsubscribe (false)"`
	Reminder string `json:"reminder,omitempty" jsonschema:"Optional task reminder HH:MM, weekday@HH:MM (0 Sunday), or - to silence. Default keeps existing setting."`
	Before   *int   `json:"before,omitempty" jsonschema:"Optional event lead time in minutes (0, 15, 60)"`
	Last     *int   `json:"last,omitempty" jsonschema:"Optional deadline lead time in minutes (0, 60, 1440)"`
}
type draftBody struct {
	Edit     subscriptionEdit  `json:"edit"`
	Briefing *briefingProposal `json:"briefing,omitempty"`
	Drop     *draftDrop        `json:"drop,omitempty"`
	Cycle    *cycleSpec        `json:"cycle,omitempty"`
}

type draftDrop struct {
	Revision int    `json:"revision"`
	Version  string `json:"version"`
	Start    string `json:"start"`
	End      string `json:"end"`
}

func (d draftBody) previous(p Prefs) json.RawMessage {
	rule := p.Games[d.Edit.Game]
	if d.Edit.Drop != "" {
		effective := p.codePrefs(d.Edit.Game, d.Edit.Drop)
		rule = Rule{Types: []string{}, Codes: &effective}
	}
	return json.RawMessage(pack(rule))
}

var errDraft = errors.New("请核对游戏、任务和提醒时间，再生成预览")

func (d draftBody) apply(p Prefs, reminderOverride *string) (Rule, error) {
	e := d.Edit
	rule, exists := p.Games[e.Game]
	if !exists && (e.Task != "" || e.Kind == "code") {
		// Creating a task or code rule must not silence existing single-event reminders.
		rule = defaultEventRule()
	}
	if e.Enable == nil || findGame(e.Game).ID == "" || (e.Task == "") == (e.Kind == "") {
		return rule, errDraft
	}
	if rule.Types == nil {
		rule.Types = []string{}
	}
	codeOptions := e.Mode != "" || e.Deadline != nil || e.Calendar != nil
	if (e.Kind != "code" && (codeOptions || e.Drop != "" || e.Category != "")) || (!*e.Enable && codeOptions) {
		return rule, errDraft
	}
	if !*e.Enable && (e.Reminder != "" || e.Before != nil || e.Last != nil) {
		return rule, errDraft
	}
	if e.Task != "" {
		if e.Before != nil || e.Last != nil || d.Cycle == nil || d.Cycle.ID != e.Task || d.Cycle.Game != e.Game || d.Cycle.Conflict {
			return rule, errDraft
		}
		if rule.Tasks == nil {
			rule.Tasks = map[string]string{}
		}
		if !*e.Enable {
			delete(rule.Tasks, e.Task)
		} else {
			v := e.Reminder
			if reminderOverride != nil {
				// An explicit empty value on the site resets a custom clock.
				v = *reminderOverride
			} else if v == "" {
				v = rule.Tasks[e.Task]
			}
			if len(v) > 5 && d.Cycle.Days != 7 {
				return rule, errDraft
			}
			rule.Tasks[e.Task] = v
		}
	} else if e.Reminder != "" {
		return rule, errDraft
	} else if e.Kind == "code" {
		category := e.Category
		if category == "live" {
			category = ""
		}
		if category == "" && !supportsCodes(e.Game) || category != "" && ((category != permanent && category != welfare) || e.Drop != "") || e.Before != nil || e.Last != nil {
			return rule, errDraft
		}
		r := p.categoryPrefs(e.Game, e.Drop, category)
		if !*e.Enable {
			r = codeRule{Mode: "off"}
		} else {
			if !r.any() && !codeOptions {
				r.Mode = "first"
				if category != "" {
					r.Mode = "each"
				}
			}
			if e.Mode != "" {
				r.Mode = e.Mode
			}
			if e.Deadline != nil {
				r.Deadline = *e.Deadline
			}
			if e.Calendar != nil {
				r.Calendar = *e.Calendar
			}
			if !r.valid() || !r.any() {
				return rule, errDraft
			}
		}
		if e.Drop != "" {
			if d.Drop == nil || p.DropRules == nil {
				return rule, errDraft
			}
			p.DropRules[e.Drop] = r
			if !p.valid() {
				return rule, errDraft
			}
			return Rule{Types: []string{}, Codes: &r}, nil
		}
		var next *codeRule
		if r.any() {
			next = &r
		}
		switch category {
		case permanent:
			rule.Permanent = next
		case welfare:
			rule.Welfare = next
		default:
			rule.Codes = next
		}
	} else {
		if !validKind(e.Kind) {
			return rule, errDraft
		}
		if !*e.Enable {
			rule.Types = slices.DeleteFunc(rule.Types, func(k string) bool { return k == e.Kind })
		} else {
			if !slices.Contains(rule.Types, e.Kind) {
				rule.Types = append(rule.Types, e.Kind)
			}
			if e.Before != nil {
				rule.Before = *e.Before
			}
			if e.Last != nil {
				rule.Last = *e.Last
			}
		}
	}
	if len(rule.Tasks) == 0 && len(rule.Types) == 0 && !rule.hasCodes() {
		delete(p.Games, e.Game)
	} else {
		if p.Games == nil {
			return rule, errDraft
		}
		p.Games[e.Game] = rule
	}
	if !p.valid() {
		return rule, errDraft
	}
	return rule, nil
}
func (s *assistantSession) preview(in subscriptionEdit) (map[string]any, error) {
	if in.Enable == nil || !slices.Contains(s.games, in.Game) && !*in.Enable {
		return nil, errDraft
	}
	body := draftBody{Edit: in}
	if in.Drop != "" {
		if !s.allowed(in.Game) || in.Kind != "code" {
			return nil, errDraft
		}
		drop, err := currentDrop(s.tx, in.Drop, in.Game, s.at.Unix())
		if err != nil {
			return nil, err
		}
		if drop.Category != "" {
			return nil, errDraft
		}
		body.Drop = &draftDrop{drop.Revision, drop.Version, drop.Start, drop.End}
		if s.prefs.DropRules == nil {
			s.prefs.DropRules = map[string]codeRule{}
		}
	}
	if in.Task != "" {
		book, err := readCycles(s.tx)
		if err != nil {
			return nil, err
		}
		for _, c := range book.catalog(s.at) {
			if c.Game == in.Game && c.ID == in.Task {
				body.Cycle = &c
				break
			}
		}
	}
	// Neither the current preference nor its existence for an ungranted game
	// should be disclosed in the tool's response.
	allowed := s.allowed(in.Game)
	prefs := s.prefs
	if !allowed {
		prefs = Prefs{}
	}
	if prefs.Games == nil {
		prefs.Games = map[string]Rule{}
	}
	before := body.previous(prefs)
	after, err := body.apply(prefs, nil)
	if err != nil {
		return nil, err
	}
	result, err := s.newDraft(body, s.revision)
	if err != nil {
		return nil, err
	}
	result["edit"] = in
	if body.Drop != nil {
		result["drop"] = body.Drop
	}
	if allowed {
		result["before"] = before
		result["after"] = after
		result["reminders"] = s.prefs.Routine
	}
	return result, nil
}

func (s *assistantSession) newDraft(body draftBody, rev int) (toolResult, error) {
	id := token()
	_, err := s.tx.Exec("INSERT INTO assistant_drafts(token_hash,grant_id,rev,change,expires) VALUES(?,?,?,?,?)", digest(id), s.id, rev, pack(body), now()+600)
	if err != nil {
		return nil, err
	}
	return toolResult{"status": "等待站内确认", "expiresIn": 600, "url": s.origin + "/subscriptions/confirm?id=" + id}, nil
}

func (a *App) reviewDraft(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var in struct {
		Approve   *bool
		AllowGame bool
		Reminder  *string
		Codes     *codeRule
	}
	if r.Method == "POST" {
		if !read(w, r, &in) {
			return
		}
		if in.Approve == nil {
			fail(w, 400, "请选择确认或取消")
			return
		}
	}
	hash := digest(r.PathValue("id"))
	tx, err := a.db.Begin()
	if internal(w, err) {
		return
	}
	defer tx.Rollback()
	var g, client, raw, allowed, extras string
	var writable bool
	var rev int
	var expires int64
	err = tx.QueryRow(`SELECT d.grant_id,c.name,d.rev,d.change,d.expires,g.games,g.writable,g.writes FROM assistant_drafts d
 JOIN assistant_grants g ON g.id=d.grant_id JOIN assistant_clients c ON c.id=g.client
 WHERE d.token_hash=? AND g.uid=? AND g.audience=? AND g.expires>? AND d.expires>?`, hash, uid, a.origin+"/mcp", now(), now()).Scan(&g, &client, &rev, &raw, &expires, &allowed, &writable, &extras)
	if err == sql.ErrNoRows {
		fail(w, 404, "调整已失效、已处理或属于其他账号")
		return
	}
	var body draftBody
	var scope []string
	if internal(w, err) || internal(w, json.Unmarshal([]byte(raw), &body)) || internal(w, json.Unmarshal([]byte(allowed), &scope)) {
		return
	}
	if in.Approve != nil {
		if _, err = tx.Exec("DELETE FROM assistant_drafts WHERE token_hash=?", hash); internal(w, err) {
			return
		}
		if !*in.Approve {
			if !internal(w, tx.Commit()) {
				respond(w, true)
			}
			return
		}
	}
	if body.Briefing != nil {
		reviewBriefing(w, tx, uid, client, expires, rev, body.Briefing, in.Approve != nil)
		return
	}
	p, current, err := accountPrefs(tx, uid)
	if internal(w, err) {
		return
	}
	if rev != current {
		fail(w, 409, "订阅已在另一页面修改，请重新生成预览")
		return
	}
	if p.Games == nil {
		p.Games = map[string]Rule{}
	}
	game := body.Edit.Game
	if body.Cycle != nil {
		b, err := readCycles(tx)
		if internal(w, err) {
			return
		}
		if !slices.Contains(b.catalog(time.Now()), *body.Cycle) {
			fail(w, 409, "任务刷新规则有变，请重新生成预览")
			return
		}
	}
	if body.Edit.Drop != "" {
		d, err := currentDrop(tx, body.Edit.Drop, game, now())
		if err != nil || body.Drop == nil || d.Revision != body.Drop.Revision || !slices.Contains(scope, game) {
			fail(w, 409, "前瞻场次已更新或失效，请重新生成预览")
			return
		}
		if p.DropRules == nil {
			p.DropRules = map[string]codeRule{}
		}
	}
	if in.Codes != nil {
		if body.Edit.Kind != "code" || body.Edit.Enable == nil || !*body.Edit.Enable || !in.Codes.valid() || !in.Codes.any() {
			fail(w, 400, "请至少保留一种发码订阅方式")
			return
		}
		body.Edit.Mode, body.Edit.Deadline, body.Edit.Calendar = in.Codes.Mode, &in.Codes.Deadline, &in.Codes.Calendar
	}
	before := body.previous(p)
	after, err := body.apply(p, in.Reminder)
	if err != nil {
		fail(w, 400, errDraft.Error())
		return
	}
	if in.Approve == nil {
		if internal(w, tx.Commit()) {
			return
		}
		respond(w, map[string]any{"client": client, "expires": expires, "before": before, "after": after, "edit": body.Edit, "cycle": body.Cycle, "drop": body.Drop, "granted": slices.Contains(scope, game), "scopes": strings.Fields(scopeString(writable, strings.Fields(extras)...)), "routine": p.Routine})
		return
	}
	if in.AllowGame && !slices.Contains(scope, game) {
		_, err = tx.Exec("UPDATE assistant_grants SET games=? WHERE id=?", pack(append(scope, game)), g)
		if internal(w, err) {
			return
		}
	}
	var next int
	err = tx.QueryRow("UPDATE accounts SET prefs=?,rev=rev+1 WHERE id=? AND rev=? RETURNING rev", pack(p), uid, rev).Scan(&next)
	if internal(w, err) || internal(w, tx.Commit()) {
		return
	}
	respond(w, map[string]int{"revision": next})
}
