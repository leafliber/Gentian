package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func fromAddress(h http.Handler, addr, method, path, body, admin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = addr
	if strings.HasPrefix(path, "/api/") {
		r.Header.Set("Origin", "http://localhost:8080")
		r.Header.Set("X-Gentian", "1")
	}
	if admin != "" {
		r.Header.Set("Authorization", "Bearer "+admin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestRateSourceTrustAndIPv6(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "192.0.2.1/32,192.0.2.2/32")
	t.Setenv("ADMIN_ALLOWED_CIDRS", "2001:db8:1234::7/128")
	p, err := readAccess()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.0.2.1:80"
	// A forged prefix can span several header lines. Inspect only the
	// trusted suffix and the adjacent client, starting at the right.
	r.Header.Add("X-Forwarded-For", strings.Repeat("bad,", 1024)+"192.0.2.1")
	r.Header.Add("X-Forwarded-For", "2001:db8:1234::7, 192.0.2.2")
	if !p.allowAdmin(r) || p.rateKey(r) != "2001:db8:1234::/64" {
		t.Fatal("long prefix changed client")
	}
	r.Header.Set("X-Forwarded-For", strings.Repeat("bad,", 1024)+"2001:db8:1234::8, 192.0.2.2")
	if p.allowAdmin(r) || p.rateKey(r) != "2001:db8:1234::/64" {
		t.Fatal("rate bucket changed admin ACL")
	}
	for _, line := range []string{"2001:db8:1234::7, invalid", "2001:db8:1234::7" + strings.Repeat(", 192.0.2.2", 16), "2001:db8:1234::7%zone", ""} {
		r.Header.Set("X-Forwarded-For", line)
		if p.client(r).IsValid() || p.allowAdmin(r) {
			t.Fatal("invalid trusted suffix accepted")
		}
	}
	r.RemoteAddr = "[::ffff:203.0.113.1]:80"
	r.Header.Set("X-Forwarded-For", "2001:db8:1234::7")
	if p.allowAdmin(r) || p.rateKey(r) != "203.0.113.1" {
		t.Fatal("untrusted proxy or mapped IPv4")
	}
}

func TestAdminRateConcurrentIPv6(t *testing.T) {
	a := testApp(t)
	h := a.handler()
	const attempts = adminFailureLimit + 8
	results := make(chan int, attempts)
	start := make(chan struct{})
	for i := range attempts {
		go func() {
			<-start
			w := fromAddress(h, fmt.Sprintf("[2001:db8:5::%x]:80", i+1), "GET", "/api/v1/admin/status", "", "wrong")
			results <- w.Code
		}()
	}
	close(start)
	counts := map[int]int{}
	for range attempts {
		counts[<-results]++
	}
	if counts[401] != adminFailureLimit || counts[429] != attempts-adminFailureLimit {
		t.Fatal(counts)
	}
	key := digest("admin-failure:2001:db8:5::/64")
	storageExec(t, a.db, "UPDATE limits SET expires=unixepoch()+45 WHERE id=?", key)
	w := fromAddress(h, "[2001:db8:5::ff]:80", "POST", "/api/v1/admin/sync", "{}", a.admin)
	ttl, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if w.Code != 429 || ttl <= 0 || ttl > 45 || err != nil || len(a.wake) != 0 {
		t.Fatal("blocked administrator request reached handler or extended the cooldown", w.Code, ttl)
	}
	if other := fromAddress(h, "[2001:db8:6::ff]:80", "GET", "/api/v1/admin/status", "", a.admin); other.Code != 200 {
		t.Fatal("unrelated prefix blocked", other.Code)
	}
	if sqlCount(t, a, "limits WHERE id=? AND count=? AND expires<=unixepoch()+45", key, adminFailureLimit) != 1 {
		t.Fatal("blocked attempt mutated the window")
	}
}

func TestRateBucketsAcrossRoutes(t *testing.T) {
	a := testApp(t)
	cfg := sampleSMTP()
	a.smtp.Store(&cfg)
	a.mail = func(context.Context, smtpConfig, string, mailMessage) error { t.Fatal("unexpected mail"); return nil }
	h := a.handler()
	for _, tc := range []struct {
		path, key, body string
		count           int
	}{
		{"/api/v1/auth/email/request", "mail-ip", `{"email":"test@example.org"}`, 15},
		{"/api/v1/auth/email/verify", "mail-verify:", "{}", 90},
		{"/api/v1/auth/passkeys/login/options", "pk", "{}", 60},
		{"/oauth/register", "registration:", "{}", 24},
		{"/oauth/token", "oauth:", "", 90},
		{"/oauth/revoke", "oauth:", "", 90},
	} {
		storageExec(t, a.db, "INSERT OR REPLACE INTO limits VALUES(?,?,unixepoch()+60)", digest(tc.key+"2001:db8:aa::/64"), tc.count)
		if w := fromAddress(h, "[2001:db8:aa::ef]:443", "POST", tc.path, tc.body, ""); w.Code != 429 {
			t.Errorf("%s status %d", tc.path, w.Code)
		}
	}
}

func TestEmailCodeSiteBudget(t *testing.T) {
	a := testApp(t)
	cfg := sampleSMTP()
	a.smtp.Store(&cfg)
	h := a.handler()
	var sent atomic.Int32
	a.mail = func(context.Context, smtpConfig, string, mailMessage) error { sent.Add(1); return nil }
	request := func(i int) int {
		return fromAddress(h, fmt.Sprintf("192.0.2.%d:443", i), "POST", "/api/v1/auth/email/request", fmt.Sprintf(`{"email":"u%d@example.org"}`, i), "").Code
	}
	minute, hour := digest("mail-site-minute"), digest("mail-site-hour")
	storageExec(t, a.db, "INSERT INTO limits VALUES(?,?,unixepoch()+60)", minute, codeMinuteLimit-1)
	result := make(chan int, 2)
	for i := range 2 {
		go func() { result <- request(i + 1) }()
	}
	first, second := <-result, <-result
	if min(first, second) != 200 || max(first, second) != 429 || sent.Load() != 1 || sqlCount(t, a, "challenges WHERE kind='email'") != 1 {
		t.Fatal("last site-wide slot was not exclusive", first, second)
	}
	storageExec(t, a.db, "UPDATE limits SET expires=unixepoch() WHERE id=?", minute)
	storageExec(t, a.db, "UPDATE limits SET count=? WHERE id=?", codeHourLimit, hour)
	if request(3) != 429 || sqlCount(t, a, "limits WHERE id=?", digest("mail-addressu3@example.org")) != 0 {
		t.Fatal("hourly limit charged recipient")
	}
	storageExec(t, a.db, "UPDATE limits SET expires=unixepoch() WHERE id=?", hour)
	if request(3) != 200 || request(3) != 429 || sent.Load() != 2 {
		t.Fatal("expiry or per-recipient limit")
	}
	if sqlCount(t, a, "limits WHERE id IN (?,?) AND count=1", minute, hour) != 2 {
		t.Fatal("recipient rejection drained site budget")
	}
}

func TestAssistantRegistrationBudgets(t *testing.T) {
	a := testApp(t)
	h := a.handler()
	body := pack(clientInfo{Name: "Test", Redirects: []string{"http://localhost:9000/callback"}})
	register := func(i int) int {
		return fromAddress(h, fmt.Sprintf("192.0.2.%d:443", i), "POST", "/oauth/register", body, "").Code
	}
	site := digest("registration-site")
	storageExec(t, a.db, "INSERT INTO limits VALUES(?,?,unixepoch()+3600)", site, clientRegistrationsPerHour)
	if register(1) != 429 || sqlCount(t, a, "assistant_clients") != 0 {
		t.Fatal("hourly registration limit")
	}
	storageExec(t, a.db, "UPDATE limits SET expires=unixepoch() WHERE id=?", site)
	storageExec(t, a.db, `WITH RECURSIVE ids(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM ids WHERE n<?)
		INSERT INTO assistant_clients SELECT 'old'||n,'test','[]','none','',unixepoch() FROM ids`, maxAssistantClients-1)
	result := make(chan int, 2)
	for i := range 2 {
		go func() { result <- register(i + 2) }()
	}
	first, second := <-result, <-result
	if min(first, second) != 201 || max(first, second) != 429 || sqlCount(t, a, "assistant_clients") != maxAssistantClients || sqlCount(t, a, "limits WHERE id=? AND count=1", site) != 1 {
		t.Fatal("client cap was not exclusive", first, second)
	}
	storageExec(t, a.db, "UPDATE assistant_clients SET created=0 WHERE id='old1'")
	a.pruneAssistants()
	if register(4) != 201 {
		t.Fatal("registration capacity did not recover")
	}
}

func TestAssistantClientPruning(t *testing.T) {
	f := newAssistantFixture(t, false)
	a := f.a
	storageExec(t, a.db, `UPDATE assistant_clients SET created=0;
		INSERT INTO assistant_clients VALUES
		('old','test','[]','none','',unixepoch()-86400),
		('pending','test','[]','none','',1),
		('fresh','test','[]','none','',unixepoch()-3600);`)
	storageExec(t, a.db, `INSERT INTO challenges(id,kind,uid,body,expires) VALUES('review','assistant','alice',?,unixepoch()+300)`, pack(authRequest{Client: "pending"}))
	a.pruneAssistants()
	if sqlCount(t, a, "assistant_clients WHERE id IN ('fresh','pending',?)", f.client) != 3 || sqlCount(t, a, "assistant_clients WHERE id='old'") != 0 {
		t.Fatal("wrong OAuth cleanup")
	}
	f.tool("get_briefing", struct{}{}, false)
	storageExec(t, a.db, "UPDATE challenges SET expires=0 WHERE id='review'")
	a.pruneAssistants()
	if sqlCount(t, a, "assistant_clients WHERE id='pending'") != 0 {
		t.Fatal("expired consent kept the client alive")
	}
}
