package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	PermanentAI  bool   `json:"permanentAI"`
	WelfareAI    bool   `json:"welfareAI"`
	CrossCheck   bool   `json:"crossCheck"`
	Enabled      bool   `json:"enabled"`
	Images       bool   `json:"images"`
	VerifyImages bool   `json:"verifyImages"`
	Endpoint     string `json:"endpoint"`
	Model        string `json:"model"`
	Daily        int    `json:"daily"`
	Timeout      int    `json:"timeout"`
	Interval     int    `json:"interval"`
	HasKey       bool   `json:"hasKey"`
	Revision     int    `json:"revision"`
	key          string
}

func defaults() Config {
	return Config{CrossCheck: true, Enabled: true, Images: true, VerifyImages: true, Endpoint: "https://api.openai.com/v1/responses", Model: "gpt-4.1-mini", Daily: 120, Timeout: 45, Interval: 15}
}
func (a *App) config() (Config, error) {
	var c Config
	var raw, secret string
	var rev int
	err := a.db.QueryRow("SELECT body,secret,rev FROM config WHERE id=1").Scan(&raw, &secret, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults(), nil
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal([]byte(raw), &c); err != nil {
		return c, err
	}
	c.Revision = rev
	c.HasKey = secret != ""
	if c.HasKey {
		c.key, err = a.unseal(secret)
	}
	return c, err
}

type patch struct {
	Config
	Key   string `json:"key"`
	Clear bool   `json:"clear"`
}

func candidate(old Config, p patch) (Config, error) {
	c := p.Config
	c.Endpoint = strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	u, e := url.Parse(c.Endpoint)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" || len(c.Endpoint) > 500 {
		return c, errors.New("请填写 HTTPS 地址，例如 https://api.openai.com/v1/responses")
	}
	if !strings.HasSuffix(c.Endpoint, "/responses") {
		c.Endpoint += "/responses"
	}
	c.Model = strings.TrimSpace(c.Model)
	if c.Model == "" || len(c.Model) > 120 || c.Daily < 1 || c.Daily > 5000 || c.Timeout < 5 || c.Timeout > 90 || c.Interval < 5 || c.Interval > 1440 {
		return c, errors.New("检查模型名、每日上限 1–5000、超时 5–90 秒及采集周期 5–1440 分钟")
	}
	if c.Revision != old.Revision {
		return c, errors.New("配置已更新，请刷新后重试")
	}
	c.key = strings.TrimSpace(p.Key)
	if p.Clear {
		c.key = ""
	} else if c.key == "" {
		if c.Endpoint != old.Endpoint && old.HasKey {
			return c, errors.New("更换接口时请重新输入密钥或明确清除密钥")
		}
		c.key = old.key
	}
	if len(c.key) > 4096 || strings.ContainsAny(c.key, "\r\n") {
		return c, errors.New("密钥格式无效")
	}
	c.HasKey = c.key != ""
	return c, nil
}
func (a *App) saveConfig(w http.ResponseWriter, r *http.Request) {
	var p patch
	if !read(w, r, &p) {
		return
	}
	a.configMu.Lock()
	defer a.configMu.Unlock()
	old, e := a.config()
	if internal(w, e) {
		return
	}
	c, e := candidate(old, p)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	secret := ""
	if c.HasKey {
		secret = a.seal(c.key)
	}
	requeue := c.Enabled != old.Enabled || c.Images != old.Images || c.VerifyImages != old.VerifyImages || c.Endpoint != old.Endpoint || c.Model != old.Model || c.key != old.key
	c.Revision++
	t, e := a.db.Begin()
	if internal(w, e) {
		return
	}
	defer t.Rollback()
	_, e = t.Exec("INSERT OR REPLACE INTO config VALUES(1,?,?,?)", pack(c), secret, c.Revision)
	if internal(w, e) {
		return
	}
	if requeue {
		// Keep the previous published version visible until a replacement passes validation.
		cutoff := now() - 86400*7
		_, e = t.Exec("UPDATE docs SET state='queued',note='解析配置已变更，等待重新解析',updated=?,retry=0,attempts=0 WHERE seen>?", now(), cutoff)
	} else {
		_, e = t.Exec("UPDATE docs SET retry=0 WHERE state='retry'")
	}
	if internal(w, e) || internal(w, t.Commit()) {
		return
	}
	notify(a.wake)
	notify(a.parse)
	respond(w, c)
}
func usageDate() string { return time.Now().In(cn).Format(time.DateOnly) }
func (a *App) reserve(limit int) bool {
	result, e := a.db.Exec(`INSERT INTO usage VALUES(?,1,0,0) ON CONFLICT(day) DO UPDATE SET calls=calls+1 WHERE calls<?`, usageDate(), limit)
	if e != nil {
		return false
	}
	n, _ := result.RowsAffected()
	return n == 1
}
func (a *App) testAI(w http.ResponseWriter, r *http.Request) {
	var p patch
	if !read(w, r, &p) {
		return
	}
	prev, e := a.config()
	if internal(w, e) {
		return
	}
	c, e := candidate(prev, p)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	if c.key == "" {
		fail(w, 400, "请先输入密钥")
		return
	}
	c.Daily = min(c.Daily, prev.Daily)
	d := Document{Game: "ys", Title: "连通性测试活动", Text: "活动时间 2027/03/12 10:00 ~ 2027/03/19 03:59", Reference: "2027-03-01"}
	out, e := a.extract(r.Context(), c, d)
	if e != nil {
		fail(w, 502, e.Error())
		return
	}
	if len(out) == 0 {
		fail(w, 502, "响应中没有识别到测试活动")
		return
	}
	respond(w, true)
}
func (a *App) status(w http.ResponseWriter, r *http.Request) {
	c, e := a.config()
	if internal(w, e) {
		return
	}
	list := []map[string]any{}
	for _, g := range games {
		var checked, ok int64
		var n int
		var msg string
		e = a.db.QueryRow("SELECT checked,success,total,err FROM sources WHERE game=?", g.ID).Scan(&checked, &ok, &n, &msg)
		if e != nil && e != sql.ErrNoRows {
			internal(w, e)
			return
		}
		var docs, scheduled, subscribers int
		var paused bool
		e = a.db.QueryRow(`SELECT (SELECT count(*) FROM docs WHERE game=?),
		 (SELECT count(*) FROM events JOIN docs ON events.doc=docs.id WHERE docs.game=?),
		 (SELECT count(*) FROM accounts WHERE json_type(prefs,?)='object'),
		 EXISTS(SELECT 1 FROM paused_games WHERE game=?)`, g.ID, g.ID, "$.games."+g.ID, g.ID).Scan(&docs, &scheduled, &subscribers, &paused)
		if internal(w, e) {
			return
		}
		list = append(list, map[string]any{"id": g.ID, "name": g.Name, "studio": g.Studio, "region": g.Region, "host": g.host, "paused": paused, "documents": docs, "events": scheduled, "subscribers": subscribers, "checked": checked, "success": ok, "total": n, "error": msg})
	}
	counts := map[string]int{}
	rows, e := a.db.Query("SELECT state,count(*) FROM docs WHERE seen>? GROUP BY state", now()-86400*7)
	if internal(w, e) {
		return
	}
	for rows.Next() {
		var k string
		var n int
		if e = rows.Scan(&k, &n); e != nil {
			rows.Close()
			internal(w, e)
			return
		}
		counts[k] = n
	}
	rows.Close()
	if internal(w, rows.Err()) {
		return
	}
	var calls, inputs, outputs, total, documents, users, calendars, mail, push, paused int
	e = a.db.QueryRow(`SELECT (SELECT count(*) FROM events),(SELECT count(*) FROM docs),
	 count(*),count(calendar),count(*) FILTER(WHERE json_extract(prefs,'$.email')=1),
	 (SELECT count(DISTINCT uid) FROM active_devices),(SELECT count(*) FROM paused_notifications) FROM accounts`).Scan(&total, &documents, &users, &calendars, &mail, &push, &paused)
	if internal(w, e) {
		return
	}
	week := []map[string]any{}
	today := time.Now().In(cn)
	for days := 6; days >= 0; days-- {
		date := today.AddDate(0, 0, -days).Format(time.DateOnly)
		calls, inputs, outputs = 0, 0, 0
		e = a.db.QueryRow("SELECT calls,inputs,outputs FROM usage WHERE day=?", date).Scan(&calls, &inputs, &outputs)
		if e != sql.ErrNoRows && internal(w, e) {
			return
		}
		week = append(week, map[string]any{"day": date, "calls": calls})
	}
	logs, e := readSummaries(a.db, "", 24, 0)
	if internal(w, e) {
		return
	}
	visible, e := a.allEvents()
	if internal(w, e) {
		return
	}
	countsByGame := map[string]int{}
	pending, merged := 0, 0
	for _, v := range visible {
		countsByGame[v.Game]++
		if v.Tentative && !v.Cancelled {
			pending++
		}
		for _, alias := range v.Aliases {
			if alias != v.Drop+"-live" {
				merged++
			}
		}
	}
	art, e := a.artStatus()
	if internal(w, e) {
		return
	}
	for _, g := range list {
		id := g["id"].(string)
		g["publicEvents"] = countsByGame[id]
		g["art"] = art[id]
		rewards, err := a.rewardStatus(id)
		if internal(w, err) {
			return
		}
		g["rewards"] = rewards
		if supportsCodes(id) {
			source, err := a.codeStatus(id)
			if internal(w, err) {
				return
			}
			g["codes"] = source
		}
	}
	respond(w, map[string]any{"storage": a.storageStatus(), "publicEvents": len(visible), "pending": pending, "merged": merged, "config": c, "sources": list, "counts": counts, "calls": calls, "inputs": inputs, "outputs": outputs, "events": total, "logs": logs, "smtp": a.smtp.Load().Enabled, "documents": documents, "users": users, "channels": map[string]int{"email": mail, "calendar": calendars, "push": push, "paused": paused}, "week": week})
}

func denyRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

// Treat protocol, transition, test and documentation ranges conservatively.
// See the IANA IPv4 and IPv6 special-purpose address registries. Restricting
// IPv6 to the allocated global unicast block also excludes NAT64 prefixes.
var ipv6Global = netip.MustParsePrefix("2000::/3")
var specialDestinations = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3ffe::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

// Media, Responses, push and web-configured SMTP share this policy.
func publicIP(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && (ip.Is4() || ipv6Global.Contains(ip)) &&
		!includes(specialDestinations, ip)
}

func dialPublic(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	dial := net.Dialer{Timeout: 10 * time.Second}
	return dialPublicIPs(ctx, network, port, ips, dial.DialContext)
}

// Dial a checked literal, never the name again after resolving it.
func dialPublicIPs(ctx context.Context, network, port string, ips []netip.Addr, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	for _, ip := range ips {
		if !publicIP(ip) {
			continue
		}
		conn, e := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if e == nil {
			return conn, nil
		}
	}
	return nil, fmt.Errorf("unreachable public endpoint")
}

func safeTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = dialPublic
	return t
}
