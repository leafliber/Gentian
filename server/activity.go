package main

import (
	"log"
	"net/http"
)

// Only wrap account writes. GET /me, tasks and changes are polled even when
// nobody is interacting with the site. Never treat a failed write as activity.
type actionResponse struct {
	http.ResponseWriter
	status int
}

func (w *actionResponse) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (a *App) accountAction(w http.ResponseWriter, r *http.Request, next http.Handler) {
	result := &actionResponse{ResponseWriter: w, status: http.StatusOK}
	next.ServeHTTP(result, r)
	if result.status/100 != 2 {
		return
	}
	// Wait for the handler's transaction to finish before using the single
	// database connection. Recheck the original session, never a client UID.
	at := now()
	_, err := a.db.Exec(`UPDATE account_activity SET last_active=?
		WHERE uid=(SELECT uid FROM sessions WHERE id=? AND expires>?) AND last_active<=?`,
		at, signed(r, "session"), at, at-activityInterval)
	if err != nil {
		log.Printf("account activity update failed (%T)", err)
	}
}

const activityInterval = 5 * 60

// The authenticated POST itself is the signal for accountAction. There is
// no client-supplied timestamp, page URL or input data.
func (a *App) visit(w http.ResponseWriter, r *http.Request) {
	if a.require(w, r) != "" && read(w, r, &struct{}{}) {
		respond(w, true)
	}
}

func (a *App) calendarAccess(uid string) {
	at := now()
	if _, err := a.db.Exec("UPDATE account_activity SET last_calendar=? WHERE uid=? AND last_calendar<=?", at, uid, at-activityInterval); err != nil {
		log.Printf("calendar activity update failed (%T)", err)
	}
}

type userActivity struct {
	Activity      string `json:"activity"`
	ObservedSince int64  `json:"observedSince"`
	LastLogin     int64  `json:"lastLogin"`
	LastActive    int64  `json:"lastActive"`
	LastCalendar  int64  `json:"lastCalendar"`
	LastAssistant int64  `json:"lastAssistant"`
	IdleDays      int64  `json:"idleDays"`
}

// Dashboard bands are mutually exclusive. Only idle_since measures continuous
// inactivity across all tracked channels. Future policies can use a different
// cutoff against that column without depending on these display labels.
const activityGroups = `WITH activity AS (
 SELECT *, CASE
  WHEN last_active>?1 THEN 'week'
  WHEN last_active>?2 THEN 'month'
  WHEN last_calendar>?2 OR last_assistant>?2 THEN 'service'
  WHEN idle_since<=?3 THEN 'inactive'
  WHEN idle_since<=?2 THEN 'quiet'
  ELSE 'observing' END AS band
 FROM account_activity) `

func activityCutoffs(at int64) []any {
	return []any{idleCutoff(at, 7), idleCutoff(at, 30), idleCutoff(at, 90)}
}

// Compare idle_since against this absolute time for any minimum idle period.
func idleCutoff(at int64, days uint32) int64 {
	return at - int64(days)*86400
}

func countActivity(q queryer, clause string, args []any, counts map[string]int) (int, error) {
	rows, err := q.Query(activityGroups+"SELECT t.band,count(*)"+clause+" GROUP BY t.band", args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var band string
		var count int
		if err = rows.Scan(&band, &count); err != nil {
			return 0, err
		}
		counts[band] = count
		total += count
	}
	return total, rows.Err()
}
