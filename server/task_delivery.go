package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

func (a *App) taskCalendar(uid string, p Prefs, at time.Time) (string, error) {
	b, err := readCycles(a.db)
	if err != nil {
		return "", err
	}
	list, err := b.occurrences(a.db, uid, p, at.AddDate(0, 0, -1), at.AddDate(0, 0, 14))
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, t := range list {
		title := findGame(t.Game).Name + " · " + t.Title
		if t.Done {
			title = "✓ " + title
		}
		// A short transparent marker at the preferred clock keeps the user's
		// availability clear. Without a reminder use the reset itself.
		marker := t.Remind
		if marker == 0 {
			marker = t.Start
		}
		line(&out, "BEGIN:VEVENT")
		line(&out, "UID:task-"+t.ID+"@gentian")
		line(&out, "DTSTAMP:"+utc(time.Unix(max(t.Start, t.Updated), 0)))
		line(&out, fmt.Sprintf("SEQUENCE:%d", t.Version))
		line(&out, "DTSTART:"+utc(time.Unix(marker, 0)))
		line(&out, "DTEND:"+utc(time.Unix(min(marker+900, t.End), 0)))
		line(&out, "TRANSP:TRANSPARENT")
		line(&out, "SUMMARY:"+esc(title))
		line(&out, "DESCRIPTION:"+esc("本期截止 "+time.Unix(t.End, 0).In(cn).Format("2006/01/02 15:04")+"（北京时间）"))
		line(&out, "URL:"+a.origin+"/subscriptions/tasks")
		if t.Remind > 0 && !t.Done && p.CalendarAlarms {
			line(&out, "BEGIN:VALARM")
			line(&out, "ACTION:DISPLAY")
			line(&out, "TRIGGER:PT0S")
			line(&out, "DESCRIPTION:"+esc(title))
			line(&out, "END:VALARM")
		}
		line(&out, "END:VEVENT")
	}
	return out.String(), nil
}
func (a *App) taskBatches(b cycleBook, t target, at time.Time) map[string][]occurrence {
	groups := map[string][]occurrence{}
	// Most ticks have no due reminders. Generate the time window first,
	// reading progress only for accounts with a delivery candidate.
	due := b.instances(t.prefs, at, at.Add(time.Second))
	due = slices.DeleteFunc(due, func(v occurrence) bool {
		return v.Remind == 0 || v.Remind > at.Unix() || v.Remind <= at.Unix()-600
	})
	list, err := withProgress(a.db, t.uid, due)
	if err != nil {
		return nil
	}
	for _, v := range list {
		if v.Done {
			continue
		}
		slot := fmt.Sprintf("tasks/%s/%s/%d", t.uid, t.id, v.Remind)
		if t.prefs.Routine.Separate {
			slot += "/" + v.ID
		}
		k := digest(slot)
		groups[k] = append(groups[k], v)
	}
	return groups
}

func (a *App) dispatchTasks(ctx context.Context, all []target, at time.Time, collect collectDelivery) {
	if len(all) == 0 {
		return
	}
	book, err := readCycles(a.db)
	if err != nil {
		return
	}
	started := time.Now()
	at = at.Truncate(time.Second)
	for _, t := range all {
		if ctx.Err() != nil {
			return
		}
		for key := range a.taskBatches(book, t, at) {
			collect(t, deliveryCandidate{
				key: key, separate: t.prefs.Routine.Separate,
				prepare: func() *notification {
					return a.taskNotification(t, key, at.Add(time.Since(started)).Truncate(time.Second))
				},
			})
		}
	}
}

func (a *App) taskNotification(t target, key string, at time.Time) *notification {
	var paused bool
	if a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM paused_notifications WHERE uid=?) OR EXISTS(SELECT 1 FROM deliveries WHERE id=? AND done=1)", t.uid, key).Scan(&paused) != nil || paused {
		return nil
	}
	p, _, err := accountPrefs(a.db, t.uid)
	if err != nil || t.id == "email" && !p.Email {
		return nil
	}
	t.prefs = p
	fresh, err := readCycles(a.db)
	if err != nil {
		return nil
	}
	group := a.taskBatches(fresh, t, at)[key]
	if len(group) == 0 {
		return nil
	}
	var labels []string
	for _, v := range group {
		labels = append(labels, findGame(v.Game).Name+" · "+v.Title)
	}
	title := fmt.Sprintf("还有 %d 项周期任务", len(group))
	body := strings.Join(labels[:min(6, len(labels))], "、")
	if len(labels) > 6 {
		body += " 等"
	}
	return &notification{
		path: "/subscriptions/tasks", title: title, body: body,
		email: func() mailContent { return tasksMail(group, p.Routine) },
	}
}
