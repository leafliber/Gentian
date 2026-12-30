package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"time"
)

var briefingSections = []string{"daily", "weekly", "deadlines", "starts", "codes", "changes", "briefs"}

type briefingOptions struct {
	Timezone  string   `json:"timezone"`
	Time      string   `json:"time"`
	Range     string   `json:"range"`
	Sections  []string `json:"sections"`
	SkipEmpty bool     `json:"skipEmpty"`
	Dedupe    bool     `json:"dedupe"`
}
type briefingProfile struct {
	Revision int             `json:"revision"`
	Settings briefingOptions `json:"settings"`
}

func (o briefingOptions) valid() bool {
	if o.Timezone == "" || (routineSettings{Zone: o.Timezone}).location() == nil || !clockPattern.MatchString(o.Time) || !slices.Contains([]string{"24h", "3d", "7d", "week"}, o.Range) || len(o.Sections) == 0 || len(o.Sections) > len(briefingSections) {
		return false
	}
	for i, k := range o.Sections {
		if !slices.Contains(briefingSections, k) || slices.Contains(o.Sections[:i], k) {
			return false
		}
	}
	return true
}
func readBriefing(q prefReader, uid string, p Prefs) (briefingProfile, error) {
	var profile briefingProfile
	var raw string
	err := q.QueryRow("SELECT rev,settings FROM assistant_briefings WHERE uid=?", uid).Scan(&profile.Revision, &raw)
	if err == sql.ErrNoRows {
		zone := p.Routine.Zone
		if zone == "" {
			zone = serverZone
		}
		profile.Settings = briefingOptions{Timezone: zone, Time: "20:00", Range: "24h", Sections: slices.Clone(briefingSections), SkipEmpty: true, Dedupe: true}
		return profile, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &profile.Settings)
	}
	return profile, err
}

func saveBriefing(w http.ResponseWriter, tx *sql.Tx, uid string, in briefingProfile) {
	if !in.Settings.valid() || in.Revision < 0 {
		fail(w, 400, errProfile.Error())
		return
	}
	var rev int
	var err error
	if in.Revision == 0 {
		err = tx.QueryRow("INSERT INTO assistant_briefings(uid,rev,settings) VALUES(?,1,?) ON CONFLICT(uid) DO NOTHING RETURNING rev", uid, pack(in.Settings)).Scan(&rev)
	} else {
		err = tx.QueryRow("UPDATE assistant_briefings SET rev=rev+1,settings=? WHERE uid=? AND rev=? RETURNING rev", pack(in.Settings), uid, in.Revision).Scan(&rev)
	}
	if err == sql.ErrNoRows {
		fail(w, 409, "简报偏好已经改变，请刷新后重试")
		return
	}
	if internal(w, err) || internal(w, tx.Commit()) {
		return
	}
	in.Revision = rev
	respond(w, in)
}
func (a *App) briefingSettings(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var in briefingProfile
	if r.Method == "PUT" && !read(w, r, &in) {
		return
	}
	tx, err := a.db.Begin()
	if internal(w, err) {
		return
	}
	defer tx.Rollback()
	if r.Method == "PUT" {
		saveBriefing(w, tx, uid, in)
		return
	}
	p, _, err := accountPrefs(tx, uid)
	if internal(w, err) {
		return
	}
	result, err := readBriefing(tx, uid, p)
	if !internal(w, err) && !internal(w, tx.Commit()) {
		respond(w, result)
	}
}

// A signed-in browser can preview its own feed without an MCP token. Never
// consume the connection's incremental delivery state during this preview.
func (a *App) previewSiteBriefing(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var in struct {
		Settings briefingOptions
		Grant    string
	}
	if !read(w, r, &in) {
		return
	}
	if !in.Settings.valid() {
		fail(w, 400, errProfile.Error())
		return
	}
	if !a.limit("preview-brief:"+uid, 30, 60) {
		fail(w, 429, "预览过于频繁，请稍后再试")
		return
	}
	tx, err := a.db.Begin()
	if internal(w, err) {
		return
	}
	defer tx.Rollback()
	s := assistantSession{tx: tx, uid: uid, at: time.Now().Truncate(time.Second), origin: a.origin}
	s.briefingPrefs.Settings = in.Settings
	if in.Grant != "" {
		var raw string
		if tx.QueryRow("SELECT games FROM assistant_grants WHERE id=? AND uid=? AND audience=? AND expires>?", in.Grant, uid, a.origin+"/mcp", now()).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &s.games) != nil {
			fail(w, 409, "连接已失效，请刷新后重试")
			return
		}
	} else {
		for _, g := range games {
			s.games = append(s.games, g.ID)
		}
	}
	s.prefs, s.revision, err = accountPrefs(tx, uid)
	if internal(w, err) {
		return
	}
	result, err := s.briefing(briefingInput{Personalized: true})
	if !internal(w, err) && !internal(w, tx.Rollback()) {
		respond(w, result)
	}
}

type briefingEdit struct {
	Timezone  string   `json:"timezone,omitempty" jsonschema:"IANA timezone, e.g. Asia/Shanghai"`
	Time      string   `json:"time,omitempty" jsonschema:"HH:MM local time for the client scheduler"`
	Range     string   `json:"range,omitempty" jsonschema:"24h, 3d, 7d, or week (through Sunday)"`
	Sections  []string `json:"sections,omitempty" jsonschema:"Replace the entire selection with a nonempty subset of daily, weekly, deadlines, starts, codes, changes, briefs"`
	SkipEmpty *bool    `json:"skipEmpty,omitempty"`
	Dedupe    *bool    `json:"dedupe,omitempty"`
}
type briefingProposal struct {
	Before briefingOptions `json:"before"`
	After  briefingOptions `json:"after"`
}

func (s *assistantSession) previewBriefing(in briefingEdit) (toolResult, error) {
	profile := s.briefingPrefs
	next := profile.Settings
	if in.Timezone != "" {
		next.Timezone = in.Timezone
	}
	if in.Time != "" {
		next.Time = in.Time
	}
	if in.Range != "" {
		next.Range = in.Range
	}
	if in.Sections != nil {
		next.Sections = in.Sections
	}
	if in.SkipEmpty != nil {
		next.SkipEmpty = *in.SkipEmpty
	}
	if in.Dedupe != nil {
		next.Dedupe = *in.Dedupe
	}
	if !next.valid() || pack(next) == pack(profile.Settings) {
		return nil, errProfile
	}
	body := draftBody{Briefing: &briefingProposal{Before: profile.Settings, After: next}}
	result, err := s.newDraft(body, profile.Revision)
	if err != nil {
		return nil, err
	}
	result["briefing"] = body.Briefing
	result["scheduler"] = "仅保存偏好。定时查询需用户在支持计划任务的客户端另行启用或更新。"
	return result, nil
}

func reviewBriefing(w http.ResponseWriter, tx *sql.Tx, uid, client string, expires int64, rev int, proposal *briefingProposal, approve bool) {
	p, _, err := accountPrefs(tx, uid)
	if internal(w, err) {
		return
	}
	current, err := readBriefing(tx, uid, p)
	if internal(w, err) {
		return
	}
	if current.Revision != rev || pack(current.Settings) != pack(proposal.Before) {
		fail(w, 409, "简报偏好已变化，请重新生成预览")
		return
	}
	if approve {
		saveBriefing(w, tx, uid, briefingProfile{rev, proposal.After})
		return
	}
	if !internal(w, tx.Commit()) {
		respond(w, toolResult{"client": client, "expires": expires, "briefing": proposal})
	}
}
