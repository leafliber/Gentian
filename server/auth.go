package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"math/big"
	"net/http"
	"strings"
)

func (a *App) authRoutes(m *http.ServeMux) {
	for _, root := range []string{"/api/v1/auth/", "/api/v1/me/"} {
		m.HandleFunc("POST "+root+"email/request", a.requestCode)
		m.HandleFunc("POST "+root+"email/verify", a.verifyCode)
		m.HandleFunc("POST "+root+"passkeys/{action}/options", a.keyOptions)
		m.HandleFunc("POST "+root+"passkeys/{action}/verify", a.keyVerify)
	}
	m.HandleFunc("POST /api/v1/auth/logout", a.logout)
	m.HandleFunc("DELETE /api/v1/me/passkeys/{id}", a.detach)
	m.HandleFunc("DELETE /api/v1/me/email", a.detach)
	m.HandleFunc("GET /api/v1/me", a.me)
	m.HandleFunc("POST /api/v1/me/activity", a.visit)
}
func (a *App) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "gt_" + name, Value: value, MaxAge: age, Path: "/", Secure: strings.HasPrefix(a.origin, "https:"), HttpOnly: true, SameSite: http.SameSiteLaxMode})
}
func signed(r *http.Request, k string) string {
	c, e := r.Cookie("gt_" + k)
	if e != nil || len(c.Value) < 32 {
		return ""
	}
	return digest(c.Value)
}
func (a *App) uid(r *http.Request) string {
	var id string
	a.db.QueryRow("SELECT uid FROM sessions WHERE id=? AND expires>?", signed(r, "session"), now()).Scan(&id)
	return id
}
func (a *App) require(w http.ResponseWriter, r *http.Request) string {
	id := a.uid(r)
	// A tab may still be editing another account after a separate tab signed in.
	if expected := r.Header.Get("X-Gentian-Account"); expected != "" && id != "" && id != expected {
		fail(w, 409, "登录账号已切换，请刷新后再继续")
		return ""
	}
	if id == "" {
		fail(w, 401, "请重新登录后再继续")
	}
	return id
}
func (a *App) recent(w http.ResponseWriter, r *http.Request) string {
	id := a.require(w, r)
	if id == "" {
		return ""
	}
	var created int64
	a.db.QueryRow("SELECT created FROM sessions WHERE id=?", signed(r, "session")).Scan(&created)
	if created < now()-900 {
		fail(w, 403, "请退出并重新登录，再管理登录方式")
		return ""
	}
	return id
}

const sessionAge = 30 * 86400

type authFailure struct {
	status  int
	message string
}

func (e authFailure) Error() string { return e.message }

func authFailed(w http.ResponseWriter, err error) bool {
	if f, ok := err.(authFailure); ok {
		fail(w, f.status, f.message)
		return true
	}
	return internal(w, err)
}

// The caller serializes credential changes through session creation. No
// request reads or response writes belong in this critical section.
func (a *App) newSession(old, uid string) (string, error) {
	raw := token()
	t, err := a.db.Begin()
	if err != nil {
		return "", err
	}
	defer t.Rollback()
	if _, err = t.Exec("DELETE FROM devices WHERE session=?", old); err != nil {
		return "", err
	}
	if _, err = t.Exec("DELETE FROM sessions WHERE id=?", old); err != nil {
		return "", err
	}
	if _, err = t.Exec("INSERT INTO sessions VALUES(?,?,?,?)", digest(raw), uid, now()+sessionAge, now()); err != nil {
		return "", err
	}
	return raw, t.Commit()
}

func (a *App) verified(w http.ResponseWriter, raw string, err error) {
	if authFailed(w, err) {
		return
	}
	if raw != "" {
		a.cookie(w, "session", raw, sessionAge)
	}
	a.cookie(w, "challenge", "", -1)
	respond(w, true)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	id := signed(r, "session")
	_, e := a.db.Exec("DELETE FROM devices WHERE session=?", id)
	if internal(w, e) {
		return
	}
	_, e = a.db.Exec("DELETE FROM sessions WHERE id=?", id)
	if internal(w, e) {
		return
	}
	a.cookie(w, "session", "", -1)
	a.cookie(w, "challenge", "", -1)
	respond(w, true)
}
func (a *App) limit(k string, n, ttl int) bool {
	res, e := a.db.Exec(`INSERT INTO limits VALUES(?,1,?) ON CONFLICT(id) DO UPDATE SET count=CASE WHEN expires<=? THEN 1 ELSE count+1 END,expires=CASE WHEN expires<=? THEN excluded.expires ELSE expires END WHERE count<? OR expires<=?`, digest(k), now()+int64(ttl), now(), now(), n, now())
	if e != nil {
		return false
	}
	affected, _ := res.RowsAffected()
	return affected == 1
}
func (a *App) checkPurpose(w http.ResponseWriter, r *http.Request) (string, bool) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/me/") {
		id := a.recent(w, r)
		return id, id != ""
	}
	if a.uid(r) != "" {
		fail(w, 409, "请使用登录方式管理入口")
		return "", false
	}
	return "", true
}
func (a *App) codeMAC(id, code string) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte("email" + id + code))
	return hex.EncodeToString(mac.Sum(nil))
}
func (a *App) requestCode(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.checkPurpose(w, r)
	if !ok {
		return
	}
	smtp := a.smtp.Load()
	if !smtp.Enabled {
		fail(w, 503, "站点暂未启用邮件服务，请使用通行密钥")
		return
	}
	var v struct{ Email string }
	if !read(w, r, &v) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(v.Email))
	if !validMailbox(email) {
		fail(w, 400, "邮箱地址无效")
		return
	}
	if !a.limit("mail-ip"+a.access.client(r).String(), 15, 600) || !a.limit("mail-address"+email, 1, 60) || !a.limit("mail-hour"+email, 8, 3600) {
		fail(w, 429, "发送过于频繁，请稍后重试")
		return
	}
	raw := token()
	id := digest(raw)
	n, e := rand.Int(rand.Reader, big.NewInt(1000000))
	if internal(w, e) {
		return
	}
	code := fmt.Sprintf("%06d", n)
	a.authMu.Lock()
	_, e = a.db.Exec("DELETE FROM challenges WHERE kind='email' AND address=?", email)
	if e == nil {
		_, e = a.db.Exec("INSERT INTO challenges VALUES(?,'email',?,?,?,?,0)", id, uid, email, a.codeMAC(id, code), now()+300)
	}
	a.authMu.Unlock()
	if internal(w, e) {
		return
	}
	if a.sendMail(r.Context(), *smtp, email, "", verificationMail(code, uid != "")) != nil {
		a.db.Exec("DELETE FROM challenges WHERE id=?", id)
		fail(w, 502, "验证码发送失败，请稍后再试")
		return
	}
	a.cookie(w, "challenge", raw, 300)
	respond(w, true)
}
func (a *App) verifyCode(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.checkPurpose(w, r)
	if !ok {
		return
	}
	if !a.limit("mail-verify:"+a.access.client(r).String(), 90, 300) {
		fail(w, 429, "验证过于频繁，请稍后重试")
		return
	}
	var v struct{ Code string }
	if !read(w, r, &v) {
		return
	}
	// An authenticated binding must still be authorized after a slow read.
	if uid != "" && a.recent(w, r) == "" {
		return
	}
	raw, err := a.redeemCode(uid, signed(r, "session"), signed(r, "challenge"), v.Code)
	a.verified(w, raw, err)
}

func (a *App) redeemCode(uid, old, id, code string) (string, error) {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	var email, mac string
	e := a.db.QueryRow("UPDATE challenges SET attempts=attempts+1 WHERE id=? AND uid=? AND kind='email' AND attempts<5 AND expires>? RETURNING address,body", id, uid, now()).Scan(&email, &mac)
	if e != nil || !hmac.Equal([]byte(mac), []byte(a.codeMAC(id, code))) {
		return "", authFailure{400, "验证码错误或已过期"}
	}
	if _, e = a.db.Exec("DELETE FROM challenges WHERE id=?", id); e != nil {
		return "", e
	}
	if uid != "" {
		result, err := a.db.Exec("UPDATE accounts SET email=? WHERE id=? AND email IS NULL", email, uid)
		if err != nil {
			return "", authFailure{409, "此邮箱已绑定其他账号"}
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return "", authFailure{409, "请先解绑原邮箱"}
		}
		return "", nil
	}
	e = a.db.QueryRow("SELECT id FROM accounts WHERE email=?", email).Scan(&uid)
	if errors.Is(e, sql.ErrNoRows) {
		uid = token()
		_, e = a.db.Exec("INSERT INTO accounts(id,email,created) VALUES(?,?,?)", uid, email, now())
	}
	if e != nil {
		return "", e
	}
	return a.newSession(old, uid)
}

type account struct {
	id, name string
	creds    []webauthn.Credential
}

func (u account) WebAuthnID() []byte                         { return []byte(u.id) }
func (u account) WebAuthnName() string                       { return u.name }
func (u account) WebAuthnDisplayName() string                { return u.name }
func (u account) WebAuthnCredentials() []webauthn.Credential { return u.creds }
func (a *App) user(uid string) (account, error) {
	u := account{id: uid}
	if e := a.db.QueryRow("SELECT coalesce(email,'Gentian '||substr(id,1,7)) FROM accounts WHERE id=?", uid).Scan(&u.name); e != nil {
		return u, e
	}
	rows, e := a.db.Query("SELECT body FROM passkeys WHERE uid=?", uid)
	if e != nil {
		return u, e
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		var cred webauthn.Credential
		if e = rows.Scan(&body); e != nil {
			return u, e
		}
		if e = json.Unmarshal([]byte(body), &cred); e != nil {
			return u, e
		}
		u.creds = append(u.creds, cred)
	}
	return u, rows.Err()
}
func (a *App) keyOptions(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.checkPurpose(w, r)
	if !ok {
		return
	}
	if !a.limit("pk"+a.access.client(r).String(), 60, 300) {
		fail(w, 429, "请稍后再试")
		return
	}
	var opts any
	var data *webauthn.SessionData
	var e error
	action := r.PathValue("action")
	switch {
	case action == "register":
		var u account
		if uid == "" {
			id := token()
			u = account{id: id, name: "Gentian " + id[:7]}
		} else {
			u, e = a.user(uid)
			if internal(w, e) {
				return
			}
		}
		excludes := []protocol.CredentialDescriptor{}
		for _, k := range u.creds {
			excludes = append(excludes, k.Descriptor())
		}
		opts, data, e = a.wa.BeginRegistration(u, webauthn.WithExclusions(excludes))
	case action == "login" && uid == "":
		opts, data, e = a.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	default:
		fail(w, 400, "登录方式无效")
		return
	}
	if internal(w, e) {
		return
	}
	raw := token()
	_, e = a.db.Exec("INSERT INTO challenges VALUES(?,?,?,'',?,?,0)", digest(raw), "key:"+action, uid, pack(data), now()+300)
	if internal(w, e) {
		return
	}
	a.cookie(w, "challenge", raw, 300)
	respond(w, opts)
}
func (a *App) keyVerify(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.checkPurpose(w, r)
	if !ok {
		return
	}
	// Claim the one-time challenge before parsing WebAuthn input. Scan
	// finishes the statement, releasing the DB connection before any HTTP I/O.
	action := r.PathValue("action")
	var raw string
	var sess webauthn.SessionData
	e := a.db.QueryRow("DELETE FROM challenges WHERE id=? AND kind=? AND uid=? AND expires>? RETURNING body", signed(r, "challenge"), "key:"+action, uid, now()).Scan(&raw)
	if e != nil || json.Unmarshal([]byte(raw), &sess) != nil {
		fail(w, 400, "验证已失效，请重试")
		return
	}
	if action == "register" {
		registration, err := protocol.ParseCredentialCreationResponse(r)
		if err != nil {
			fail(w, 400, "注册验证失败，请重试")
			return
		}
		if uid != "" && a.recent(w, r) == "" {
			return
		}
		session, err := a.registerKey(uid, signed(r, "session"), sess, registration)
		a.verified(w, session, err)
		return
	}
	login, err := protocol.ParseCredentialRequestResponse(r)
	if err != nil {
		fail(w, 401, "通行密钥验证失败")
		return
	}
	session, err := a.loginKey(signed(r, "session"), sess, login)
	a.verified(w, session, err)
}

func (a *App) registerKey(uid, old string, sess webauthn.SessionData, response *protocol.ParsedCredentialCreationData) (string, error) {
	u := account{id: string(sess.UserID)}
	if uid != "" {
		var err error
		u, err = a.user(uid)
		if err != nil {
			return "", err
		}
	}
	key, err := a.wa.CreateCredential(u, sess, response)
	if err != nil {
		return "", authFailure{400, "注册验证失败，请重试"}
	}
	a.authMu.Lock()
	defer a.authMu.Unlock()
	t, err := a.db.Begin()
	if err != nil {
		return "", err
	}
	defer t.Rollback()
	if uid == "" {
		if _, err = t.Exec("INSERT INTO accounts(id,created) VALUES(?,?)", u.id, now()); err != nil {
			return "", err
		}
	}
	if _, err = t.Exec("INSERT INTO passkeys VALUES(?,?,?,?)", hex.EncodeToString(key.ID), u.id, pack(key), now()); err != nil {
		return "", authFailure{409, "此通行密钥无法绑定"}
	}
	if err = t.Commit(); err != nil || uid != "" {
		return "", err
	}
	return a.newSession(old, u.id)
}

func (a *App) loginKey(old string, sess webauthn.SessionData, response *protocol.ParsedCredentialAssertionData) (string, error) {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	user, cred, err := a.wa.ValidatePasskeyLogin(func(raw, handle []byte) (webauthn.User, error) { return a.user(string(handle)) }, sess, response)
	if err != nil || cred.Authenticator.CloneWarning {
		return "", authFailure{401, "通行密钥验证失败"}
	}
	uid := string(user.WebAuthnID())
	if _, err = a.db.Exec("UPDATE passkeys SET body=? WHERE id=? AND uid=?", pack(cred), hex.EncodeToString(cred.ID), uid); err != nil {
		return "", err
	}
	return a.newSession(old, uid)
}

func (a *App) detach(w http.ResponseWriter, r *http.Request) {
	uid := a.recent(w, r)
	if uid != "" && !authFailed(w, a.removeCredential(uid, r.PathValue("id"))) {
		respond(w, true)
	}
}

func (a *App) removeCredential(uid, key string) error {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	t, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer t.Rollback()
	if key != "" {
		_, err = t.Exec("DELETE FROM passkeys WHERE id=? AND uid=?", key, uid)
	} else {
		_, err = t.Exec("UPDATE accounts SET email=NULL,prefs=json_set(prefs,'$.email',json('false')),rev=rev+1 WHERE id=?", uid)
	}
	if err != nil {
		return err
	}
	var count int
	err = t.QueryRow("SELECT (email IS NOT NULL)+(SELECT count(*) FROM passkeys WHERE uid=?) FROM accounts WHERE id=?", uid, uid).Scan(&count)
	if err != nil {
		return err
	}
	if count < 1 {
		return authFailure{409, "请至少保留一种登录方式"}
	}
	return t.Commit()
}
