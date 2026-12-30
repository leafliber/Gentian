package main

import (
	"crypto/subtle"
	"database/sql"
	"fmt"
	"net/http"
)

const (
	adminFailureLimit = 20
	adminWindow       = 300
	codeMinuteLimit   = 60
	codeHourLimit     = 300
)

type limitWriter interface {
	Exec(string, ...any) (sql.Result, error)
}

// Fixed windows start with the first accepted attempt. Rejected requests
// neither extend a window nor increase its counter.
func takeLimit(db limitWriter, key string, maxCount, seconds int) (bool, error) {
	res, err := db.Exec(`INSERT INTO limits(id,count,expires) VALUES(?,1,unixepoch()+?)
		ON CONFLICT(id) DO UPDATE SET
		count=CASE WHEN expires<=unixepoch() THEN 1 ELSE count+1 END,
		expires=CASE WHEN expires<=unixepoch() THEN excluded.expires ELSE expires END
		WHERE count<? OR expires<=unixepoch()`, digest(key), seconds, maxCount)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (a *App) limit(key string, maxCount, seconds int) bool {
	ok, err := takeLimit(a.db, key, maxCount, seconds)
	return err == nil && ok
}

func (a *App) allowEmailCode(source, email string) bool {
	if !a.limit("mail-ip"+source, 15, 600) {
		return false
	}
	// Count only accepted sends against the site budget. A global refusal
	// must not consume the user's per-address quota or create address rows.
	tx, err := a.db.Begin()
	if err != nil {
		return false
	}
	defer tx.Rollback()
	for _, q := range []struct {
		key            string
		count, seconds int
	}{
		{"mail-site-minute", codeMinuteLimit, 60},
		{"mail-site-hour", codeHourLimit, 3600},
		{"mail-address" + email, 1, 60},
		{"mail-hour" + email, 8, 3600},
	} {
		if ok, err := takeLimit(tx, q.key, q.count, q.seconds); err != nil || !ok {
			return false
		}
	}
	return tx.Commit() == nil
}

// The single SQLite connection serializes the pre-check, comparison and
// failure count. Never read the body or write to the client in this transaction.
func (a *App) verifyAdminToken(r *http.Request) (int64, error) {
	key := "admin-failure:" + a.access.rateKey(r)
	authorization := r.Header.Get("Authorization")
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var retry int64
	err = tx.QueryRow(`SELECT expires-unixepoch() FROM limits
		WHERE id=? AND count>=? AND expires>unixepoch()`, digest(key), adminFailureLimit).Scan(&retry)
	if err == nil {
		return retry, authFailure{429, fmt.Sprintf("管理令牌验证失败次数过多，请在 %d 秒后重试", retry)}
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	if subtle.ConstantTimeCompare([]byte(authorization), []byte("Bearer "+a.admin)) == 1 {
		return 0, nil
	}
	if _, err := takeLimit(tx, key, adminFailureLimit, adminWindow); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return 0, authFailure{401, "需要有效的管理令牌"}
}
