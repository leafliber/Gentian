package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

func rewardKey(game string) string { return "rewards-" + game }

var rewardOrigins = map[string]string{"bwiki": "BWIKI", "miyoushe": "米游社", "kuro": "库街区", "taptap": "TapTap", "notices": "官方公告", "community": "Gachage"}

type rewardFeed struct {
	name    string
	success int64
	hits    []rewardHit
	note    string
	wait    int64
	failed  bool
}

func (a *App) rewardStatus(game string) (codeStatus, error) {
	var status codeStatus
	err := a.db.QueryRow(`SELECT min(enabled),max(checked),max(success),min(next),max(failures),group_concat(note,' · ' ORDER BY feed) FROM reward_feeds WHERE game=?`, game).
		Scan(&status.Enabled, &status.Checked, &status.Success, &status.Next, &status.Failures, &status.Note)
	_, status.Busy = a.codeRunning.Load(rewardKey(game))
	return status, err
}
func (a *App) controlRewards(w http.ResponseWriter, r *http.Request) {
	game := r.PathValue("game")
	if findGame(game).ID == "" {
		http.NotFound(w, r)
		return
	}
	key := rewardKey(game)
	if r.Method == "PUT" {
		var v struct{ Enabled *bool }
		if !read(w, r, &v) {
			return
		}
		if v.Enabled == nil {
			fail(w, 400, "请指定来源状态")
			return
		}
		if _, e := a.db.Exec("UPDATE reward_feeds SET enabled=?,next=0 WHERE game=?", *v.Enabled, game); internal(w, e) {
			return
		}
	} else {
		if _, busy := a.codeRunning.LoadOrStore(key, true); busy {
			fail(w, 409, "福利码正在同步")
			return
		}
		a.codeWake[key] <- true
	}
	respond(w, true)
}

func (a *App) rewardLoop(ctx context.Context, game string) {
	key := rewardKey(game)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	manual := false
	for ctx.Err() == nil {
		var due bool
		if !manual {
			a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM reward_feeds WHERE game=? AND enabled AND next<=?) AND NOT EXISTS(SELECT 1 FROM paused_games WHERE game=?)", game, now(), game).Scan(&due)
			if due {
				_, busy := a.codeRunning.LoadOrStore(key, true)
				due = !busy
			}
		}
		if manual || due {
			if err := a.rewardSync(ctx, game, manual); err != nil && ctx.Err() == nil {
				a.db.Exec("UPDATE reward_feeds SET next=?,note='兑换码同步中断，稍后重试' WHERE game=? AND next<=?", now()+300, game, now())
			}
			a.codeRunning.Delete(key)
		}
		select {
		case <-ctx.Done():
			return
		case manual = <-a.codeWake[key]:
		case <-tick.C:
			manual = false
		}
	}
}

func (a *App) rewardSync(ctx context.Context, game string, manual bool) error {
	at := now()
	rows, e := a.db.Query(`SELECT feed,success FROM reward_feeds WHERE game=? AND (? OR (enabled AND next<=?)) ORDER BY feed`, game, manual, at)
	if e != nil {
		return e
	}
	var feeds []rewardFeed
	for rows.Next() {
		var r rewardFeed
		if err := rows.Scan(&r.name, &r.success); err != nil {
			rows.Close()
			return err
		}
		feeds = append(feeds, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range feeds {
		r := &feeds[i]
		f := codeFetch{app: a, game: game, at: at}
		run, cancel := context.WithTimeout(ctx, 120*time.Second)
		label := rewardOrigins[r.name]
		r.wait = 1800
		switch r.name {
		case "miyoushe":
			r.hits, e = f.hoyoRewards(run)
		case "kuro":
			r.hits, e = f.kuroRewards(run)
		case "notices":
			r.hits, e = f.noticeRewards(run)
		case "taptap":
			r.hits, e = f.tapRewards(run)
		case "bwiki":
			r.hits, e = f.wiki(run)
			r.wait = 6 * 3600
		case "community":
			r.hits, e = f.wavesCommunity(run)
			r.wait = 6 * 3600
		default:
			e = errRewardFormat
		}
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.note = fmt.Sprintf("%s %d 条", label, len(r.hits))
		if e != nil {
			r.failed = true
			r.note = label + " 读取失败，保留历史（" + e.Error() + "）"
			r.wait = max(900, f.retryAt-at)
			if r.name == "taptap" {
				r.wait = 6 * 3600
			}
		}
		if len(f.issues) > 0 {
			r.note += " · " + strings.Join(f.issues, " · ")
		}
	}
	return a.saveRewards(game, feeds, at)
}

// Use one stable record per (CN game, literal value) so a correction, a
// second source or a category update never resets redemption marks.
func rewardID(game, value string) string { return "codes-" + game + "-gift-" + digest(value)[:20] }
func (d *codeDrop) applyReward(hit rewardHit, at int64) {
	s := hit.codeSource
	s.Values = []string{hit.value}
	if s.At == 0 {
		s.At = at
	}
	i := slices.IndexFunc(d.Sources, func(old codeSource) bool { return old.Key == s.Key })
	if i < 0 {
		d.Sources = append(d.Sources, s)
	} else {
		if s.Community {
			s.At = d.Sources[i].At
		}
		// A partial reread (e.g. image recognition is now off) must
		// not re-open a code whose deadline was already confirmed.
		if s.End == "" && s.Category != permanent {
			s.End = d.Sources[i].End
		}
		if s.Reward == "" {
			s.Reward = d.Sources[i].Reward
		}
		d.Sources[i] = s
	}
	// Newest official evidence wins over a Wiki label. Contradictory
	// confirmed deadlines are left for review, never silently extended.
	slices.SortStableFunc(d.Sources, func(a, b codeSource) int {
		if a.Community != b.Community {
			if a.Community {
				return 1
			}
			return -1
		}
		return int(b.At - a.At)
	})
	primary := d.Sources[0]
	d.Category = primary.Category
	d.End, d.Conflict = primary.End, false
	c := &d.Codes[0]
	c.Reward, c.Revoked = primary.Reward, primary.Withdrawn
	if !primary.Community {
		c.Released = primary.At
	}
	for _, src := range d.Sources[1:] {
		if c.Reward == "" {
			c.Reward = src.Reward
		}
		if src.Withdrawn || src.End == "" || src.Community && !primary.Community && (primary.End != "" || primary.Category == permanent) {
			continue
		}
		switch {
		case d.End == "" || len(d.End) == 10 && strings.HasPrefix(src.End, d.End+"T"):
			d.End = src.End
		case len(src.End) == 10 && strings.HasPrefix(d.End, src.End+"T"):
		case d.End != src.End:
			d.Conflict = true
		}
	}
	if d.End != "" {
		d.Category = welfare
	}
	if d.Conflict {
		d.End = ""
	}
	// Either source may still list a code after its original post ages
	// out of the official feed. Evidence priority only affects the fields.
	d.Checked = at
}

func (a *App) saveRewards(game string, feeds []rewardFeed, at int64) error {
	t, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer t.Rollback()
	drops, e := loadDrops(t, "WHERE game=?", game)
	if e != nil {
		return e
	}
	known := map[string]codeDrop{}
	live := map[string]bool{}
	for _, d := range drops {
		if d.Category == "" {
			for _, c := range d.Codes {
				live[c.Value] = true
			}
		} else {
			known[d.ID] = d
		}
	}
	current := map[string]codeDrop{}
	notifyNew := map[string]bool{}
	for _, r := range feeds {
		if !r.failed {
			for _, h := range r.hits {
				if !isPublicReward(h.value) || live[h.value] || h.At > at || h.Key == "" || h.Category != permanent && h.Category != welfare {
					continue
				}
				id := rewardID(game, h.value)
				d, ok := current[id]
				if !ok {
					d = known[id]
					if d.ID == "" {
						anchor := h.At
						if anchor == 0 {
							anchor = at
						}
						d = codeDrop{ID: id, Game: game, Anchor: anchor, Codes: []giftCode{{Value: h.value, ID: "gift-" + digest(id + "|" + h.value)[:24], Found: at}}}
					} else {
						d.Codes = slices.Clone(d.Codes)
						d.Sources = slices.Clone(d.Sources)
					}
				}
				h.Origin = rewardOrigins[r.name]
				d.applyReward(h, at)
				current[id] = d
				// Bootstrap each feed separately. A failed Wiki fetch on the first
				// run must not turn its later historical import into a notification.
				if r.success > 0 && (h.Community || h.At >= r.success) {
					notifyNew[id] = true
				}
			}
		}
		if _, e = t.Exec(`UPDATE reward_feeds SET checked=?,success=CASE WHEN ? THEN success ELSE ? END,next=?,failures=CASE WHEN ? THEN min(6,failures+1) ELSE 0 END,note=? WHERE game=? AND feed=?`, at, r.failed, at, at+r.wait, r.failed, r.note, game, r.name); e != nil {
			return e
		}
	}
	var fresh []codeDrop
	for id, d := range current {
		prev := known[id]
		// A successful reread is not an edit. Preserve history and revision.
		prev.Checked = d.Checked
		if pack(prev) == pack(d) {
			if _, e = t.Exec("UPDATE code_drops SET body=? WHERE id=?", pack(d), id); e != nil {
				return e
			}
			continue
		}
		if prev.ID == "" && !d.available(at) {
			continue
		}
		if e = writeDrop(t, &d, at, d.codeTitle()+" · "+d.sourceLabel()); e != nil {
			return e
		}
		if prev.ID == "" && notifyNew[id] && d.available(at) && !d.Conflict {
			fresh = append(fresh, d)
		}
	}
	if e = queueRewards(t, fresh, at); e != nil {
		return e
	}
	return t.Commit()
}

func writeDrop(t *sql.Tx, d *codeDrop, at int64, note string) error {
	d.Revision++
	d.Updated = at
	body := pack(d)
	if _, e := t.Exec(`INSERT INTO code_drops VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET anchor=excluded.anchor,body=excluded.body`, d.ID, d.Game, d.Anchor, body); e != nil {
		return e
	}
	_, e := t.Exec("INSERT INTO code_history(campaign,at,revision,note,body) VALUES(?,?,?,?,?)", d.ID, at, d.Revision, note, body)
	return e
}
