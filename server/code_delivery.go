package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type codeRule struct {
	Mode     string `json:"mode"`
	Deadline bool   `json:"deadline"`
	Calendar bool   `json:"calendar"`
}

func (r codeRule) valid() bool { return r.Mode == "off" || r.Mode == "first" || r.Mode == "each" }
func (r codeRule) any() bool {
	return r.Mode == "first" || r.Mode == "each" || r.Deadline || r.Calendar
}
func (p Prefs) codePrefs(game, drop string) codeRule {
	if r, ok := p.DropRules[drop]; ok {
		return r
	}
	if r := p.Games[game].Codes; r != nil {
		return *r
	}
	return codeRule{Mode: "off"}
}
func (r *codeRule) validReward(category string) bool {
	if r == nil {
		return true
	}
	if !r.any() || !r.valid() || r.Mode == "first" {
		return false
	}
	return category == welfare || (!r.Deadline && !r.Calendar)
}
func (r Rule) hasCodes() bool {
	return r.Codes != nil && r.Codes.any() || r.Permanent != nil && r.Permanent.any() || r.Welfare != nil && r.Welfare.any()
}
func (p Prefs) categoryPrefs(game, drop, category string) codeRule {
	var r *codeRule
	switch category {
	case "":
		return p.codePrefs(game, drop)
	case permanent:
		r = p.Games[game].Permanent
	case welfare:
		r = p.Games[game].Welfare
	}
	if r != nil {
		return *r
	}
	return codeRule{Mode: "off"}
}
func (p Prefs) dropPrefs(d codeDrop) codeRule { return p.categoryPrefs(d.Game, d.ID, d.Category) }
func (a *App) codeMarks(uid string) (map[string]bool, error) {
	return readCodeMarks(a.db, uid)
}
func readCodeMarks(q queryer, uid string) (map[string]bool, error) {
	rows, e := q.Query("SELECT code FROM code_marks WHERE uid=?", uid)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	marks := map[string]bool{}
	for rows.Next() {
		var key string
		if e = rows.Scan(&key); e != nil {
			return nil, e
		}
		marks[key] = true
	}
	return marks, rows.Err()
}

// Queue recipient IDs atomically with the newly observed codes. Existing
// rows are the durable deduplication boundary across restarts and replays.
func queueCodes(t *sql.Tx, d codeDrop, fresh []giftCode, first bool, at int64) error {
	var keys []string
	for _, c := range fresh {
		published := c.Released
		if published == 0 {
			for _, s := range d.Sources {
				if slices.Contains(s.Values, c.Value) {
					published = max(published, s.At)
				}
			}
		}
		if !c.Revoked && published <= at && published >= at-7200 {
			keys = append(keys, c.ID)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	all, e := targets(t)
	if e != nil {
		return e
	}
	for _, dest := range all {
		r := dest.prefs.dropPrefs(d)
		if r.Mode != "each" && !(first && r.Mode == "first") {
			continue
		}
		key := digest(pack([]string{"new-code", d.ID, dest.uid, dest.id, keys[0]}))
		ready := at + 60
		codes := slices.Clone(keys)
		if r.Mode == "each" {
			var raw, old string
			e = t.QueryRow("SELECT id,codes FROM code_jobs WHERE campaign=? AND uid=? AND channel=? AND ready>? ORDER BY ready LIMIT 1", d.ID, dest.uid, dest.id, at).Scan(&old, &raw)
			if e == nil {
				var pending []string
				if e = json.Unmarshal([]byte(raw), &pending); e != nil {
					return e
				}
				if _, e = t.Exec("UPDATE code_jobs SET codes=? WHERE id=?", pack(append(pending, keys...)), old); e != nil {
					return e
				}
				continue
			}
			if e != sql.ErrNoRows {
				return e
			}
		}
		if _, e = t.Exec("INSERT OR IGNORE INTO code_jobs VALUES(?,?,?,?,?,?,?)", key, dest.uid, dest.id, d.ID, ready, first, pack(codes)); e != nil {
			return e
		}
	}
	return nil
}

type codeJob struct {
	key, uid, channel, drop string
	ready                   int64
	first                   bool
	ids                     []string
}

func (a *App) pendingCodes(at int64) ([]codeJob, error) {
	rows, e := a.db.Query(`SELECT j.id,j.uid,j.channel,j.campaign,j.ready,j.first,j.codes FROM code_jobs j LEFT JOIN deliveries d ON j.id=d.id
 WHERE j.ready<=? AND j.ready>? AND (d.id IS NULL OR (d.done=0 AND d.attempts<3 AND d.retry<=?))`, at, at-3600, at)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var jobs []codeJob
	for rows.Next() {
		var j codeJob
		var raw string
		if e = rows.Scan(&j.key, &j.uid, &j.channel, &j.drop, &j.ready, &j.first, &raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &j.ids); e != nil {
			return nil, e
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

const pruneCodeJobsSQL = `DELETE FROM code_jobs WHERE ready<? OR EXISTS (
 SELECT 1 FROM deliveries d WHERE d.id=code_jobs.id AND d.done=1)`

func (a *App) dispatchCodes(ctx context.Context, all []target, at int64, collect collectDelivery) {
	if _, err := a.db.Exec(pruneCodeJobsSQL, at-3600); err != nil {
		return
	}
	a.db.Exec("DELETE FROM code_reads WHERE at<?", at-7*daySeconds)
	if len(all) == 0 {
		return
	}
	jobs, e := a.pendingCodes(at)
	if e != nil {
		return
	}
	byTarget := map[[2]string]target{}
	for _, t := range all {
		byTarget[[2]string{t.uid, t.id}] = t
	}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return
		}
		if dest, ok := byTarget[[2]string{j.uid, j.channel}]; ok {
			collect(dest, deliveryCandidate{key: j.key, prepare: func() *notification { return a.codeNotification(dest, j, at) }})
		}
	}
	drops, e := recentDrops(a.db, at)
	if e != nil {
		return
	}
	deadlines := map[[2]string]bool{}
	for _, d := range drops {
		end, e := time.Parse(time.RFC3339, d.End)
		if e != nil || !d.available(at) || end.Unix()-at > 3600 {
			continue
		}
		if d.Category == welfare {
			group := [2]string{d.Game, d.End}
			if deadlines[group] {
				continue
			}
			deadlines[group] = true
		}
		for _, dest := range all {
			if ctx.Err() != nil {
				return
			}
			if !dest.prefs.dropPrefs(d).Deadline {
				continue
			}
			key := digest(pack([]string{"code-end", d.ID, d.End, dest.uid, dest.id}))
			if d.Category == welfare {
				key = digest(pack([]string{"welfare-end", d.Game, d.End, dest.uid, dest.id}))
			}
			collect(dest, deliveryCandidate{key: key, prepare: func() *notification {
				return a.codeNotification(dest, codeJob{key: key, drop: d.ID}, at)
			}})
		}
	}
}
func (a *App) codeNotification(t target, j codeJob, at int64) *notification {
	at = max(at, now())
	if j.ready != 0 && j.ready <= at-3600 {
		return nil
	}
	var p Prefs
	var raw string
	if a.db.QueryRow("SELECT prefs FROM accounts WHERE id=? AND id NOT IN (SELECT uid FROM paused_notifications)", t.uid).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &p) != nil || t.id == "email" && !p.Email {
		return nil
	}
	drops, e := loadDrops(a.db, "WHERE id=?", j.drop)
	if e != nil || len(drops) != 1 {
		return nil
	}
	d := drops[0]
	if d.Category != "" {
		return a.rewardNotification(t, j, p, d, at)
	}
	if !d.available(at) {
		return nil
	}
	rule := p.dropPrefs(d)
	ending := len(j.ids) == 0
	if ending {
		end, e := time.Parse(time.RFC3339, d.End)
		if !rule.Deadline || e != nil || end.Unix()-at > 3600 || j.key != digest(pack([]string{"code-end", d.ID, d.End, t.uid, t.id})) {
			return nil
		}
	} else if rule.Mode != "each" && !(rule.Mode == "first" && j.first) {
		return nil
	}
	marks, e := a.codeMarks(t.uid)
	if e != nil {
		return nil
	}
	var list []giftCode
	for _, c := range d.Codes {
		if c.Revoked || marks[c.ID] || c.Released > at || !ending && !slices.Contains(j.ids, c.ID) {
			continue
		}
		list = append(list, c)
	}
	if len(list) == 0 {
		return nil
	}
	title := findGame(d.Game).Name + " · " + d.codeTitle()
	body := fmt.Sprintf("新公布 %d 条兑换码，打开查看并复制。", len(list))

	if ending {
		body = fmt.Sprintf("还有 %d 条未标记，%s 截止（北京时间）。", len(list), strings.Replace(d.End[:16], "T", " ", 1))
	}
	return &notification{
		path: eventPath(d.ID), title: title, body: body,
		email: func() mailContent { return codesMail(d, list, ending) },
	}
}

// Batch both origins together. The job references a real drop for its game,
// while its payload contains the stable gift IDs, rechecked at delivery.
func queueRewards(t *sql.Tx, fresh []codeDrop, at int64) error {
	if len(fresh) == 0 {
		return nil
	}
	all, e := targets(t)
	if e != nil {
		return e
	}
	slices.SortFunc(fresh, func(a, b codeDrop) int { return strings.Compare(a.ID, b.ID) })
	game := fresh[0].Game
	for _, category := range []string{permanent, welfare} {
		var ids []string
		var first string
		for _, d := range fresh {
			if d.Category == category {
				if first == "" {
					first = d.ID
				}
				ids = append(ids, d.Codes[0].ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		for _, dest := range all {
			if dest.prefs.categoryPrefs(game, "", category).Mode != "each" {
				continue
			}
			// Independent feed schedules can finish seconds apart. Coalesce
			// updates in the same one-minute window, even across sync runs.
			var pending, raw string
			e = t.QueryRow(`SELECT j.id,j.codes FROM code_jobs j JOIN code_drops d ON j.campaign=d.id
                WHERE j.uid=? AND j.channel=? AND d.game=? AND j.id GLOB ? AND j.ready>? ORDER BY j.ready LIMIT 1`, dest.uid, dest.id, game, category+"-*", at).Scan(&pending, &raw)
			if e == nil {
				var previous []string
				if e = json.Unmarshal([]byte(raw), &previous); e != nil {
					return e
				}
				if _, e = t.Exec("UPDATE code_jobs SET codes=? WHERE id=?", pack(append(previous, ids...)), pending); e != nil {
					return e
				}
				continue
			}
			if e != sql.ErrNoRows {
				return e
			}
			key := category + "-" + digest(pack([]any{game, dest.uid, dest.id, ids}))
			if _, e = t.Exec("INSERT OR IGNORE INTO code_jobs VALUES(?,?,?,?,?,?,?)", key, dest.uid, dest.id, first, at+60, false, pack(ids)); e != nil {
				return e
			}
		}
	}
	return nil
}

func (a *App) rewardNotification(t target, j codeJob, p Prefs, anchor codeDrop, at int64) *notification {
	game := anchor.Game
	ending := len(j.ids) == 0
	var drops []codeDrop
	var e error
	if ending {
		end, err := time.Parse(time.RFC3339, anchor.End)
		if err != nil || end.Unix()-at > 3600 || anchor.Category != welfare || !p.dropPrefs(anchor).Deadline || j.key != digest(pack([]string{"welfare-end", game, anchor.End, t.uid, t.id})) {
			return nil
		}
		drops, e = loadDrops(a.db, `WHERE game=? AND json_extract(body,'$.category')=? AND json_extract(body,'$.end')=?`, game, welfare, anchor.End)
	} else {
		category, _, _ := strings.Cut(j.key, "-")
		if category != permanent && category != welfare || p.categoryPrefs(game, "", category).Mode != "each" {
			return nil
		}
		drops, e = loadDrops(a.db, `WHERE game=? AND json_extract(body,'$.category')=? AND json_extract(body,'$.codes[0].id') IN (SELECT value FROM json_each(?))`, game, category, pack(j.ids))
	}
	if e != nil {
		return nil
	}
	marks, e := a.codeMarks(t.uid)
	if e != nil {
		return nil
	}
	var list []giftCode
	var sources []codeSource
	var first codeDrop
	for _, d := range drops {
		if d.Conflict || !d.available(at) || marks[d.Codes[0].ID] {
			continue
		}
		if len(list) == 0 {
			first = d
		}
		c := d.Codes[0]
		label := d.sourceLabel()
		var origins []string
		for _, src := range d.Sources {
			if src.Origin != "" && !slices.Contains(origins, src.Origin) {
				origins = append(origins, src.Origin)
			}
		}
		if len(origins) > 0 {
			label += " · " + strings.Join(origins, "、")
		}
		c.Reward = strings.TrimSuffix(label+" · "+c.Reward, " · ")
		list = append(list, c)
		sources = append(sources, d.Sources...)
	}
	if len(list) == 0 {
		return nil
	}
	path := eventPath(first.ID)
	if len(list) > 1 {
		path = first.boardPath()
		if !ending {
			first.End = ""
		}
		first.Sources = sources
	}
	message := fmt.Sprintf("%s · 新收录 %d 条，打开查看并复制。", first.sourceLabel(), len(list))
	if ending {
		message = fmt.Sprintf("%s · 还有 %d 条未标记，%s 截止（北京时间）。", first.sourceLabel(), len(list), strings.Replace(first.End[:16], "T", " ", 1))
	}
	return &notification{
		path: path, title: findGame(game).Name + " · " + first.codeTitle(),
		body: message,
		email: func() mailContent {
			m := codesMail(first, list, ending)
			if len(list) > 1 && !ending && first.Category == welfare {
				m.Intro = "每条兑换码的期限和来源可在兑换码页查看。"
				m.Preview = m.Intro
			}
			return m
		},
	}
}
