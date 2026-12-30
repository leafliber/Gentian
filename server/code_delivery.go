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
		r := dest.prefs.codePrefs(d.Game, d.ID)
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
	first                   bool
	ids                     []string
}

func (a *App) pendingCodes(at int64) ([]codeJob, error) {
	rows, e := a.db.Query(`SELECT j.id,j.uid,j.channel,j.campaign,j.first,j.codes FROM code_jobs j LEFT JOIN deliveries d ON j.id=d.id
 WHERE j.ready<=? AND j.ready>? AND (d.id IS NULL OR (d.done=0 AND d.attempts<3 AND d.retry<=?))`, at, at-3600, at)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var jobs []codeJob
	for rows.Next() {
		var j codeJob
		var raw string
		if e = rows.Scan(&j.key, &j.uid, &j.channel, &j.drop, &j.first, &raw); e != nil {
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

func (a *App) dispatchCodes(ctx context.Context, all []target, at int64) {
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
			a.sendCodes(ctx, dest, j, at)
		}
	}
	drops, e := recentDrops(a.db, at)
	if e != nil {
		return
	}
	for _, d := range drops {
		end, e := time.Parse(time.RFC3339, d.End)
		if e != nil || !d.available(at) || end.Unix()-at > 3600 {
			continue
		}
		for _, dest := range all {
			if ctx.Err() != nil {
				return
			}
			if !dest.prefs.codePrefs(d.Game, d.ID).Deadline {
				continue
			}
			key := digest(pack([]string{"code-end", d.ID, d.End, dest.uid, dest.id}))
			a.sendCodes(ctx, dest, codeJob{key: key, drop: d.ID}, at)
		}
	}
}
func (a *App) sendCodes(ctx context.Context, t target, j codeJob, at int64) {
	at = max(at, now())
	var p Prefs
	var raw string
	if a.db.QueryRow("SELECT prefs FROM accounts WHERE id=? AND id NOT IN (SELECT uid FROM paused_notifications)", t.uid).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &p) != nil || t.id == "email" && !p.Email {
		return
	}
	drops, e := loadDrops(a.db, "WHERE id=?", j.drop)
	if e != nil || len(drops) != 1 || !drops[0].available(at) {
		return
	}
	d := drops[0]
	rule := p.codePrefs(d.Game, d.ID)
	ending := len(j.ids) == 0
	if ending {
		end, e := time.Parse(time.RFC3339, d.End)
		if !rule.Deadline || e != nil || end.Unix()-at > 3600 || j.key != digest(pack([]string{"code-end", d.ID, d.End, t.uid, t.id})) {
			return
		}
	} else if rule.Mode != "each" && !(rule.Mode == "first" && j.first) {
		return
	}
	marks, e := a.codeMarks(t.uid)
	if e != nil {
		return
	}
	var list []giftCode
	for _, c := range d.Codes {
		if c.Revoked || marks[c.ID] || c.Released > at || !ending && !slices.Contains(j.ids, c.ID) {
			continue
		}
		list = append(list, c)
	}
	if len(list) == 0 {
		return
	}
	title := findGame(d.Game).Name + " · " + d.title() + "兑换码"
	body := fmt.Sprintf("新公布 %d 条兑换码，打开查看并复制。", len(list))
	if ending {
		body = fmt.Sprintf("还有 %d 条未标记，%s 截止（北京时间）。", len(list), strings.Replace(d.End[:16], "T", " ", 1))
	}
	a.deliver(ctx, t, j.key, notification{
		path: eventPath(d.ID), title: title, body: body,
		email: func() mailContent { return codesMail(d, list, ending) },
	})
}
