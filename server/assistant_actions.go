package main

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

func (s *assistantSession) can(scope string) bool { return slices.Contains(s.writes, scope) }

type eventCompletionInput struct {
	ID       string `json:"id"`
	Sequence *int   `json:"sequence" jsonschema:"Event sequence returned by list_schedule"`
	Revision *int   `json:"revision" jsonschema:"Account revision returned by list_schedule"`
	Done     *bool  `json:"done"`
}

func actionableEvent(ev Event, at time.Time) bool {
	if ev.Kind != "event" && ev.Kind != "banner" || ev.Tentative || ev.Cancelled || ev.End == "" || !timeEdge(ev.End, true).After(at) {
		return false
	}
	if ev.Start == "" {
		return strings.Contains(ev.Evidence, "即日起") || strings.Contains(ev.Evidence, "现已开启") || strings.Contains(ev.Evidence, "现已开放")
	}
	start := timeEdge(ev.Start, false)
	return !start.IsZero() && !start.After(at)
}
func (s *assistantSession) setEvent(in eventCompletionInput) (toolResult, error) {
	if !s.can(eventScope) {
		return nil, errGrant
	}
	if in.Done == nil || in.Sequence == nil || in.Revision == nil || in.ID == "" {
		return nil, errOutdated
	}
	events, err := reviewedSchedules(s.tx)
	if err != nil {
		return nil, err
	}
	for _, ev := range events {
		if ev.ID != in.ID || !s.allowed(ev.Game) {
			continue
		}
		_, sub := s.prefs.match(ev)
		if !sub || ev.Sequence != *in.Sequence || !actionableEvent(ev, s.at) {
			return nil, errOutdated
		}
		if s.prefs.completed(ev) != *in.Done {
			if s.revision != *in.Revision {
				return nil, errOutdated
			}
			if s.prefs.Completed == nil {
				s.prefs.Completed = map[string]bool{}
			}
			for _, alias := range ev.Aliases {
				delete(s.prefs.Completed, alias)
			}
			if *in.Done {
				s.prefs.Completed[ev.ID] = true
			} else {
				delete(s.prefs.Completed, ev.ID)
			}
			if !s.prefs.valid() {
				return nil, errOutdated
			}
			err = s.tx.QueryRow("UPDATE accounts SET prefs=?,rev=rev+1 WHERE id=? AND rev=? RETURNING rev", pack(s.prefs), s.uid, s.revision).Scan(&s.revision)
			if err != nil {
				return nil, err
			}
		}
		return toolResult{"id": ev.ID, "done": *in.Done, "sequence": ev.Sequence, "revision": s.revision, "url": s.origin + "/?event=" + ev.ID}, nil
	}
	return nil, errOutdated
}

type codeMarksInput struct {
	Drop     string   `json:"drop"`
	Revision *int     `json:"revision" jsonschema:"Drop revision, not account revision"`
	IDs      []string `json:"ids" jsonschema:"1-30 gift code IDs from this drop, never the code strings"`
	Done     *bool    `json:"done"`
}

func (s *assistantSession) followsDrop(d codeDrop) bool {
	_, game := s.prefs.Games[d.Game]
	return game || s.prefs.DropRules[d.ID].any()
}
func published(c giftCode, at int64) bool {
	return !c.Revoked && c.Released <= at && strings.TrimSpace(c.Value) != ""
}
func (s *assistantSession) setCodes(in codeMarksInput) (toolResult, error) {
	if !s.can(codeScope) {
		return nil, errGrant
	}
	if in.Done == nil || in.Revision == nil || len(in.IDs) == 0 || len(in.IDs) > 30 {
		return nil, errOutdated
	}
	drops, err := loadDrops(s.tx, "WHERE id=?", in.Drop)
	if err != nil {
		return nil, err
	}
	if len(drops) != 1 {
		return nil, errOutdated
	}
	d := drops[0]
	at := s.at.Unix()
	if !s.allowed(d.Game) || !s.followsDrop(d) || d.Revision != *in.Revision || !d.active(at) || d.Conflict {
		return nil, errOutdated
	}
	for i, id := range in.IDs {
		if id == "" || slices.Contains(in.IDs[:i], id) || !slices.ContainsFunc(d.Codes, func(c giftCode) bool { return c.ID == id && published(c, at) }) {
			return nil, errOutdated
		}
	}
	query := "DELETE FROM code_marks WHERE uid=? AND code=?"
	if *in.Done {
		query = "INSERT OR IGNORE INTO code_marks(uid,code) VALUES(?,?)"
	}
	for _, id := range in.IDs {
		if _, err = s.tx.Exec(query, s.uid, id); err != nil {
			return nil, err
		}
	}
	return toolResult{"ids": in.IDs, "done": *in.Done, "drop": d.ID, "revision": d.Revision, "url": s.origin + d.boardPath(), "note": "仅同步 Gentian 标记，未向游戏提交兑换。"}, nil
}

type changesSeenInput struct {
	IDs []int64 `json:"ids" jsonschema:"1-30 receipt IDs explicitly requested by the user"`
}

func (s *assistantSession) visibleChange(game, old, newRaw string) (changeStamp, changeStamp, bool) {
	var before, current changeStamp
	if json.Unmarshal([]byte(old), &before) != nil || json.Unmarshal([]byte(newRaw), &current) != nil {
		return before, current, false
	}
	return before, current, s.allowed(before.Game) && s.allowed(current.Game) && (game == "" || current.Game == game) && followsChange(s.prefs, current.event())
}
func (s *assistantSession) setSeen(in changesSeenInput) (toolResult, error) {
	if !s.can(changeScope) {
		return nil, errGrant
	}
	if len(in.IDs) == 0 || len(in.IDs) > 30 {
		return nil, errOutdated
	}
	for i, id := range in.IDs {
		var old, current string
		if id <= 0 || slices.Contains(in.IDs[:i], id) || s.tx.QueryRow("SELECT previous,current FROM subscription_changes WHERE id=? AND uid=? AND at>=?", id, s.uid, s.at.Unix()-changeLifetime).Scan(&old, &current) != nil {
			return nil, errOutdated
		}
		if _, _, ok := s.visibleChange("", old, current); !ok {
			return nil, errOutdated
		}
		if _, err := s.tx.Exec("UPDATE subscription_changes SET seen=1 WHERE id=? AND uid=? AND seen=0", id, s.uid); err != nil {
			return nil, err
		}
	}
	return toolResult{"ids": in.IDs, "seen": true}, nil
}
