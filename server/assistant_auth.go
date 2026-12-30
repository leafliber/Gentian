package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"golang.org/x/oauth2"
)

const readScope = "subscriptions:read"
const writeScope = "completion:write"
const eventScope = "events:write"
const codeScope = "codes:write"
const changeScope = "changes:write"

var extraScopes = []string{eventScope, codeScope, changeScope}
var assistantScopes = append([]string{readScope, writeScope}, extraScopes...)

const (
	grantLifetime              = 90 * 86400
	unusedClientLifetime       = 86400
	clientRegistrationsPerHour = 120
	maxAssistantClients        = 10000
)

var (
	verifierPattern  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
	challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	localRedirect    = regexp.MustCompile(`^http://(127\.0\.0\.1|localhost|\[::1\]):[1-9][0-9]{0,4}(/[a-zA-Z0-9_./~-]*)?$`)
	openAIRedirect   = regexp.MustCompile(`^https://chatgpt\.com/(connector_platform_oauth_redirect|connector/oauth/[A-Za-z0-9_-]+)$`)
)

func scopeString(write bool, extra ...string) string {
	scopes := []string{readScope}
	if write {
		scopes = append(scopes, writeScope)
	}
	for _, k := range extraScopes {
		if slices.Contains(extra, k) {
			scopes = append(scopes, k)
		}
	}
	return strings.Join(scopes, " ")
}
func subsetWrites(requested, permitted []string) bool {
	for i, k := range requested {
		if !slices.Contains(extraScopes, k) || !slices.Contains(permitted, k) || slices.Contains(requested[:i], k) {
			return false
		}
	}
	return true
}
func oauthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	respond(w, map[string]string{"error": msg})
}
func (a *App) assistantRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]any{"issuer": a.origin, "authorization_endpoint": a.origin + "/oauth/authorize", "token_endpoint": a.origin + "/oauth/token", "registration_endpoint": a.origin + "/oauth/register", "revocation_endpoint": a.origin + "/oauth/revoke", "authorization_response_iss_parameter_supported": true, "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"}, "token_endpoint_auth_methods_supported": []string{"none", "client_secret_post", "client_secret_basic"}, "code_challenge_methods_supported": []string{"S256"}, "scopes_supported": assistantScopes})
	})
	resource := func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]any{"resource": a.origin + "/mcp", "resource_name": "Gentian", "authorization_servers": []string{a.origin}, "scopes_supported": assistantScopes, "bearer_methods_supported": []string{"header"}})
	}
	m.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", resource)
	m.HandleFunc("GET /.well-known/oauth-protected-resource", resource)
	m.HandleFunc("POST /oauth/register", a.registerAssistant)
	m.HandleFunc("POST /oauth/token", a.exchangeToken)
	m.HandleFunc("POST /oauth/revoke", a.exchangeToken)
	m.HandleFunc("POST /api/v1/me/assistants/review", a.reviewConsent)
	m.HandleFunc("POST /api/v1/me/assistants/consent", a.consent)
	m.HandleFunc("GET /api/v1/me/assistants", a.connections)
	m.HandleFunc("DELETE /api/v1/me/assistants/{id}/scopes/{scope}", a.removeAssistantScope)
	m.HandleFunc("GET /api/v1/me/briefing", a.briefingSettings)
	m.HandleFunc("POST /api/v1/me/briefing/preview", a.previewSiteBriefing)
	m.HandleFunc("PUT /api/v1/me/briefing", a.briefingSettings)
	m.HandleFunc("DELETE /api/v1/me/assistants/{id}", a.disconnectAssistant)
	m.HandleFunc("GET /api/v1/me/drafts/{id}", a.reviewDraft)
	m.HandleFunc("POST /api/v1/me/drafts/{id}", a.reviewDraft)
	m.HandleFunc("GET /api/v1/assistant", func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]string{"origin": a.origin, "version": buildVersion})
	})
	secure := auth.RequireBearerToken(a.verifyAssistant, &auth.RequireBearerTokenOptions{ResourceMetadataURL: a.origin + "/.well-known/oauth-protected-resource/mcp", Scopes: []string{readScope}})(a.mcpHandler())
	for _, method := range []string{"GET", "POST", "DELETE"} {
		m.HandleFunc(method+" /mcp", func(w http.ResponseWriter, r *http.Request) {
			if origin := r.Header.Get("Origin"); origin != "" && origin != a.origin {
				fail(w, 403, "Invalid origin")
				return
			}
			if r.URL.RawQuery != "" || len(r.Header.Values("Authorization")) > 1 {
				fail(w, 400, "Invalid request")
				return
			}
			secure.ServeHTTP(w, r)
		})
	}
}

func (a *App) pruneAssistants() {
	t := now()
	a.db.Exec("DELETE FROM assistant_snapshots WHERE expires<=?", t)
	a.db.Exec("DELETE FROM assistant_drafts WHERE expires<=?", t)
	a.db.Exec("DELETE FROM assistant_grants WHERE expires<=? OR (access_hash IS NULL AND created<=?)", t-86400*7, t-120)
	// Keep issued grants and in-progress consent screens usable even if
	// the registration passes its 24-hour deadline during approval.
	a.db.Exec(`DELETE FROM assistant_clients WHERE created<=?
		AND NOT EXISTS (SELECT 1 FROM assistant_grants g WHERE g.client=assistant_clients.id)
		AND id NOT IN (SELECT json_extract(body,'$.Client') FROM challenges
			WHERE kind='assistant' AND expires>? AND json_extract(body,'$.Client') IS NOT NULL)`, t-unusedClientLifetime, t)
}

type clientInfo struct {
	Name      string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
	Method    string   `json:"token_endpoint_auth_method"`
}

func (a *App) registerAssistant(w http.ResponseWriter, r *http.Request) {
	if !a.limit("registration:"+a.access.rateKey(r), 24, 3600) {
		oauthError(w, 429, "slow_down")
		return
	}
	var c clientInfo
	if json.NewDecoder(r.Body).Decode(&c) != nil || len(c.Redirects) == 0 || len(c.Redirects) > 5 || len(c.Name) > 100 || strings.ContainsAny(c.Name, "\r\n") {
		oauthError(w, 400, "invalid_client_metadata")
		return
	}
	if c.Name == "" {
		c.Name = "MCP 客户端"
	}
	if c.Method == "" {
		c.Method = "none"
	}
	if !slices.Contains([]string{"none", "client_secret_post", "client_secret_basic"}, c.Method) {
		oauthError(w, 400, "invalid_client_metadata")
		return
	}
	for _, v := range c.Redirects {
		if len(v) > 512 || !(localRedirect.MatchString(v) || v == "https://claude.ai/api/mcp/auth_callback" || openAIRedirect.MatchString(v)) {
			oauthError(w, 400, "invalid_redirect_uri")
			return
		}
	}
	id := token()
	res := map[string]any{"client_id": id, "client_id_issued_at": now(), "client_name": c.Name, "redirect_uris": c.Redirects, "token_endpoint_auth_method": c.Method, "grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}}
	secret := ""
	if c.Method != "none" {
		k := token()
		secret = digest(k)
		res["client_secret"] = k
		res["client_secret_expires_at"] = 0
	}
	created, err := a.saveAssistantClient(id, c, secret)
	if internal(w, err) {
		return
	}
	if !created {
		oauthError(w, 429, "slow_down")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(201)
	respond(w, res)
}

func (a *App) saveAssistantClient(id string, c clientInfo, secret string) (bool, error) {
	tx, err := a.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if ok, err := takeLimit(tx, "registration-site", clientRegistrationsPerHour, 3600); err != nil || !ok {
		return false, err
	}
	res, err := tx.Exec(`INSERT INTO assistant_clients(id,name,redirects,method,secret,created)
		SELECT ?,?,?,?,?,unixepoch() WHERE (SELECT count(*) FROM assistant_clients)<?`,
		id, c.Name, pack(c.Redirects), c.Method, secret, maxAssistantClients)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	return true, tx.Commit()
}

type authRequest struct {
	Client, Redirect, State, Challenge, Session string
	MayWrite                                    bool
	Writes                                      []string
}

func uniqueParams(v url.Values) bool {
	for _, vals := range v {
		if len(vals) != 1 {
			return false
		}
	}
	return true
}
func (a *App) reviewConsent(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var in struct{ Query string }
	if !read(w, r, &in) {
		return
	}
	if !a.limit("review:"+uid, 40, 600) {
		fail(w, 429, "请求过多")
		return
	}
	v, err := url.ParseQuery(in.Query)
	c := authRequest{Client: v.Get("client_id"), Redirect: v.Get("redirect_uri"), State: v.Get("state"), Challenge: v.Get("code_challenge"), Session: signed(r, "session")}
	var redirects []string
	var name, raw string
	if err != nil || !uniqueParams(v) || len(in.Query) > 8192 || v.Get("response_type") != "code" || v.Get("code_challenge_method") != "S256" || !challengePattern.MatchString(c.Challenge) || len(c.State) > 2048 || v.Get("resource") != "" && v.Get("resource") != a.origin+"/mcp" ||
		a.db.QueryRow("SELECT name,redirects FROM assistant_clients WHERE id=?", c.Client).Scan(&name, &raw) != nil || json.Unmarshal([]byte(raw), &redirects) != nil || !slices.Contains(redirects, c.Redirect) {
		fail(w, 400, "客户端或回调地址无效，请从助手重新发起授权")
		return
	}
	scopes := strings.Fields(v.Get("scope"))
	for _, scope := range scopes {
		if scope != "offline_access" && !slices.Contains(assistantScopes, scope) {
			fail(w, 400, "不支持此权限")
			return
		}
	}
	c.Writes = []string{}
	for _, k := range extraScopes {
		if len(scopes) == 0 || slices.Contains(scopes, k) {
			c.Writes = append(c.Writes, k)
		}
	}
	c.MayWrite = len(scopes) == 0 || slices.Contains(scopes, writeScope)
	key := token()
	// Cleanup may have retired an unused registration since validation.
	res, err := a.db.Exec(`INSERT INTO challenges(id,kind,uid,body,expires)
		SELECT ?,'assistant',?,?,? FROM assistant_clients WHERE id=?`, digest(key), uid, pack(c), now()+600, c.Client)
	if internal(w, err) {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 400, "客户端已失效，请从助手重新发起授权")
		return
	}
	respond(w, map[string]any{"request": key, "name": name, "redirect": c.Redirect, "mayWrite": c.MayWrite, "writes": c.Writes})
}
func (a *App) consent(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	var in struct {
		Request           string
		Games             []string
		Writes            []string
		Writable, Approve bool
	}
	if !read(w, r, &in) {
		return
	}
	tx, err := a.db.Begin()
	if internal(w, err) {
		return
	}
	defer tx.Rollback()
	var raw string
	var c authRequest
	if tx.QueryRow("DELETE FROM challenges WHERE id=? AND uid=? AND kind='assistant' AND expires>? RETURNING body", digest(in.Request), uid, now()).Scan(&raw) != nil || json.Unmarshal([]byte(raw), &c) != nil || c.Session != signed(r, "session") {
		fail(w, 409, "授权请求已过期")
		return
	}
	callback, _ := url.Parse(c.Redirect)
	out := url.Values{"iss": {a.origin}}
	if c.State != "" {
		out.Set("state", c.State)
	}
	if !in.Approve {
		out.Set("error", "access_denied")
	} else {
		if len(in.Games) == 0 || len(in.Games) > len(games) || in.Writable && !c.MayWrite || !subsetWrites(in.Writes, c.Writes) {
			fail(w, 400, "请核对授权范围")
			return
		}
		for _, g := range in.Games {
			if findGame(g).ID == "" {
				fail(w, 400, "游戏不存在")
				return
			}
		}
		grant, code := token(), token()
		_, err = tx.Exec("INSERT INTO assistant_grants(id,uid,client,audience,games,writable,writes,created,expires) VALUES(?,?,?,?,?,?,?,?,?)", grant, uid, c.Client, a.origin+"/mcp", pack(in.Games), in.Writable, strings.Join(in.Writes, " "), now(), now()+grantLifetime)
		if internal(w, err) {
			return
		}
		_, err = tx.Exec("INSERT INTO assistant_codes VALUES(?,?,?,?,?)", digest(code), grant, c.Redirect, c.Challenge, now()+120)
		if internal(w, err) {
			return
		}
		out.Set("code", code)
	}
	callback.RawQuery = out.Encode()
	if !internal(w, tx.Commit()) {
		respond(w, map[string]string{"location": callback.String()})
	}
}

func (a *App) exchangeToken(w http.ResponseWriter, r *http.Request) {
	if !a.limit("oauth:"+a.access.rateKey(r), 90, 60) {
		oauthError(w, 429, "slow_down")
		return
	}
	if r.URL.RawQuery != "" || r.ParseForm() != nil || !uniqueParams(r.PostForm) {
		oauthError(w, 400, "invalid_request")
		return
	}
	v := r.PostForm
	client, secret := v.Get("client_id"), v.Get("client_secret")
	if target := v.Get("resource"); target != "" && target != a.origin+"/mcp" {
		oauthError(w, 400, "invalid_target")
		return
	}
	method := "none"
	if secret != "" {
		method = "client_secret_post"
	}
	if id, s, ok := r.BasicAuth(); ok {
		if secret != "" || client != "" && client != id {
			oauthError(w, 400, "invalid_request")
			return
		}
		client, secret, method = id, s, "client_secret_basic"
	}
	var hash string
	if a.db.QueryRow("SELECT secret FROM assistant_clients WHERE id=? AND method=?", client, method).Scan(&hash) != nil || hash != "" && subtle.ConstantTimeCompare([]byte(hash), []byte(digest(secret))) != 1 {
		oauthError(w, 401, "invalid_client")
		return
	}
	if r.URL.Path == "/oauth/revoke" {
		key := digest(v.Get("token"))
		_, err := a.db.Exec("DELETE FROM assistant_grants WHERE client=? AND (access_hash=? OR refresh_hash=?)", client, key, key)
		if !internal(w, err) {
			w.WriteHeader(200)
		}
		return
	}
	tx, err := a.db.Begin()
	if internal(w, err) {
		return
	}
	defer tx.Rollback()
	var grant string
	switch v.Get("grant_type") {
	case "authorization_code":
		var challenge, redirect string
		verifier := v.Get("code_verifier")
		err = tx.QueryRow("DELETE FROM assistant_codes WHERE hash=? AND expires>? RETURNING grant_id,challenge,redirect", digest(v.Get("code")), now()).Scan(&grant, &challenge, &redirect)
		if err != nil || !verifierPattern.MatchString(verifier) || subtle.ConstantTimeCompare([]byte(challenge), []byte(oauth2.S256ChallengeFromVerifier(verifier))) != 1 || redirect != v.Get("redirect_uri") {
			oauthError(w, 400, "invalid_grant")
			return
		}
	case "refresh_token":
		key := digest(v.Get("refresh_token"))
		if tx.QueryRow("SELECT id FROM assistant_grants WHERE refresh_hash=? AND client=?", key, client).Scan(&grant) != nil {
			// A rotated token was replayed. Revoke its family, including pending drafts.
			if _, err = tx.Exec("DELETE FROM assistant_grants WHERE client=? AND id=(SELECT grant_id FROM assistant_used WHERE hash=?)", client, key); err == nil {
				err = tx.Commit()
			}
			if !internal(w, err) {
				oauthError(w, 400, "invalid_grant")
			}
			return
		}
		if _, err = tx.Exec("INSERT INTO assistant_used VALUES(?,?)", key, grant); internal(w, err) {
			return
		}
	default:
		oauthError(w, 400, "unsupported_grant_type")
		return
	}
	access, refresh := token(), token()
	var write bool
	var extras string
	var expires int64
	err = tx.QueryRow(`UPDATE assistant_grants SET access_hash=?,refresh_hash=?,access_until=min(expires,?)
 WHERE id=? AND client=? AND audience=? AND expires>? RETURNING writable,writes,access_until`, digest(access), digest(refresh), now()+1800, grant, client, a.origin+"/mcp", now()).Scan(&write, &extras, &expires)
	if err != nil {
		oauthError(w, 400, "invalid_grant")
		return
	}
	scope := scopeString(write, strings.Fields(extras)...)
	if v.Get("grant_type") == "refresh_token" {
		for _, requested := range strings.Fields(v.Get("scope")) {
			if requested != "offline_access" && !slices.Contains(strings.Fields(scope), requested) {
				oauthError(w, 400, "invalid_scope")
				return
			}
		}
	}
	if !internal(w, tx.Commit()) {
		respond(w, map[string]any{"token_type": "Bearer", "access_token": access, "refresh_token": refresh, "expires_in": expires - now(), "scope": scope})
	}
}

type assistantGrant struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Games     []string `json:"games"`
	Writable  bool     `json:"writable"`
	Writes    []string `json:"writes"`
	Created   int64    `json:"created"`
	Expires   int64    `json:"expires"`
	Accessed  int64    `json:"accessed"`
	Connected bool     `json:"connected"`
	OtherSite bool     `json:"otherSite,omitempty"`
	Action    string   `json:"action"`
}

func (a *App) connections(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	rows, err := a.db.Query(`SELECT g.id,c.name,g.games,g.writable,g.writes,g.created,g.expires,
		g.accessed,g.connected,g.audience<>?,g.action
		FROM assistant_grants g JOIN assistant_clients c ON c.id=g.client
		WHERE g.uid=? ORDER BY g.created DESC`, a.origin+"/mcp", uid)
	if internal(w, err) {
		return
	}
	defer rows.Close()
	list := []assistantGrant{}
	for rows.Next() {
		var g assistantGrant
		var raw, extras string
		if internal(w, rows.Scan(&g.ID, &g.Name, &raw, &g.Writable, &extras, &g.Created, &g.Expires, &g.Accessed, &g.Connected, &g.OtherSite, &g.Action)) || internal(w, json.Unmarshal([]byte(raw), &g.Games)) {
			return
		}
		g.Writes = strings.Fields(extras)
		list = append(list, g)
	}
	if !internal(w, rows.Err()) {
		respond(w, list)
	}
}
func (a *App) disconnectAssistant(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	_, err := a.db.Exec("DELETE FROM assistant_grants WHERE id=? AND uid=?", r.PathValue("id"), uid)
	if !internal(w, err) {
		respond(w, true)
	}
}
func (a *App) verifyAssistant(ctx context.Context, raw string, r *http.Request) (*auth.TokenInfo, error) {
	var uid string
	var expires int64
	var writable bool
	var extras string
	key := digest(raw)
	if len(raw) != 43 || a.db.QueryRowContext(ctx, `SELECT uid,access_until,writable,writes FROM assistant_grants WHERE access_hash=? AND audience=? AND expires>? AND access_until>?`, key, a.origin+"/mcp", now(), now()).Scan(&uid, &expires, &writable, &extras) != nil {
		return nil, auth.ErrInvalidToken
	}
	return &auth.TokenInfo{UserID: uid, Scopes: strings.Fields(scopeString(writable, strings.Fields(extras)...)), Expiration: time.Unix(expires, 0), Extra: map[string]any{"key": key}}, nil
}

func (a *App) removeAssistantScope(w http.ResponseWriter, r *http.Request) {
	uid := a.require(w, r)
	if uid == "" {
		return
	}
	scope := r.PathValue("scope")
	if scope != writeScope && !slices.Contains(extraScopes, scope) {
		fail(w, 400, "只能撤销写入权限")
		return
	}
	result, err := a.db.Exec(`UPDATE assistant_grants SET writable=CASE WHEN ? THEN 0 ELSE writable END,
 writes=trim(replace(' ' || writes || ' ', ' ' || ? || ' ', ' ')) WHERE uid=? AND id=?`, scope == writeScope, scope, uid, r.PathValue("id"))
	if internal(w, err) {
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		fail(w, 404, "连接不存在")
		return
	}
	respond(w, true)
}
