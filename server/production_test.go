package main

import (
	"archive/tar"
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaLifecycle(t *testing.T) {
	dir := t.TempDir()
	paths, err := prepareStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := reopenStorage(t, dir)
	if err = a.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(paths.database()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", paths.database())
	if err != nil {
		t.Fatal(err)
	}
	storageExec(t, db, migrations[0])
	storageExec(t, db, "INSERT INTO accounts(id,created) VALUES('kept',123)")
	db.Close()
	b := reopenStorage(t, dir)
	if sqlCount(t, b, "accounts WHERE id='kept'") != 1 || sqlCount(t, b, "sqlite_schema WHERE name='calendar_digest'") != 1 || sqlCount(t, b, "pragma_user_version WHERE user_version=?", len(migrations)) != 1 {
		t.Fatal("initial version was not upgraded")
	}
	tx, err := b.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	// Valid DDL which cannot be applied to an existing row without a default.
	err = upgradeSchema(tx, append(migrations, "CREATE TABLE scratch(id); ALTER TABLE accounts ADD COLUMN value TEXT NOT NULL"))
	tx.Rollback()
	if err == nil || sqlCount(t, b, "sqlite_schema WHERE name='scratch'") != 0 || sqlCount(t, b, "pragma_user_version WHERE user_version=?", len(migrations)) != 1 {
		t.Fatal("failed migration was not atomic")
	}
	b.db.Close()
	c := reopenStorage(t, dir)
	storageExec(t, c.db, "DROP TABLE limits")
	c.db.Close()
	if _, err := openApp(dir, c.origin); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatal("incomplete schema accepted", err)
	}
}
func TestRejectUnknownVersion(t *testing.T) {
	a := testApp(t)
	storageExec(t, a.db, "PRAGMA user_version=2000000")
	a.db.Close()
	if _, err := openApp(a.dir, a.origin); err == nil || !strings.Contains(err.Error(), "unsupported database") {
		t.Fatal(err)
	}
}
func TestTrustBoundaries(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "192.0.2.10/32,2001:db8::/64")
	t.Setenv("ADMIN_ALLOWED_CIDRS", "198.51.100.7/32")
	a := testApp(t)
	for _, tc := range []struct {
		addr, forward, want string
		allow               bool
	}{
		{"192.0.2.2:80", "198.51.100.7", "192.0.2.2", false},
		{"192.0.2.10:80", "198.51.100.7, 203.0.113.3", "203.0.113.3", false},
		{"192.0.2.10:80", "198.51.100.7, 2001:db8::1", "198.51.100.7", true},
		{"192.0.2.10:80", "bad", "invalid IP", false},
		{"192.0.2.10:80", "", "invalid IP", false},
	} {
		r := httptest.NewRequest("GET", "/api/v1/admin/status", nil)
		r.RemoteAddr = tc.addr
		r.Header.Set("X-Forwarded-For", tc.forward)
		r.Header.Set("Authorization", "Bearer "+a.admin)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if a.access.client(r).String() != tc.want || tc.allow != (w.Code == 200) || !tc.allow && w.Code != 404 {
			t.Fatal(tc, w.Code)
		}
	}
	if call(a, "GET", "admin/status", "", a.admin).Code != 404 {
		t.Fatal("blocked client reached admin")
	}
	if call(a, "GET", "games", "", "").Code != 200 {
		t.Fatal("blocked public request")
	}
	t.Setenv("TRUSTED_PROXIES", "0.0.0.0/0")
	if _, err := readAccess(); err == nil {
		t.Fatal("wildcard proxy accepted")
	}
}
func TestAdminRate(t *testing.T) {
	a := testApp(t)
	for range adminFailureLimit {
		if call(a, "GET", "admin/status", "", a.admin).Code != 200 {
			t.Fatal("valid reads consumed the failure budget")
		}
		if call(a, "GET", "admin/status", "", "bad").Code != 401 {
			t.Fatal("failed token")
		}
	}
	for _, token := range []string{"bad", a.admin} {
		w := call(a, "GET", "admin/status", "", token)
		if w.Code != 429 || w.Header().Get("Retry-After") == "" {
			t.Fatal("admin cooldown was bypassed", w.Code)
		}
	}
	storageExec(t, a.db, "UPDATE limits SET expires=unixepoch()")
	if call(a, "GET", "admin/status", "", a.admin).Code != 200 || call(a, "GET", "admin/status", "", "bad").Code != 401 {
		t.Fatal("admin lockout did not expire")
	}
}

func TestSnapshotLiveWAL(t *testing.T) {
	a := testApp(t)
	storageExec(t, a.db, "INSERT INTO config VALUES(1,?,?,1)", pack(defaults()), a.seal("sample"))
	storageExec(t, a.db, "INSERT INTO accounts(id,calendar) VALUES('abc','kept')")
	if err := a.ingest(games[0], []Document{notice()}); err != nil {
		t.Fatal(err)
	}
	storageExec(t, a.db, "UPDATE docs SET state='processing'")
	img, err := a.prepareArt([]byte(sampleArt(t, 80, 80, 10)), "icon", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.saveArt("ys", "icon", true, img); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := snapshot(a.dir, &buf); err != nil {
		t.Fatal(err)
	}
	if sqlCount(t, a, "docs WHERE state='processing'") != 1 {
		t.Fatal("backup touched source")
	}
	for _, bad := range [][]byte{nil, buf.Bytes()[:len(buf.Bytes())/2]} {
		if restoreSnapshot(t.TempDir(), bytes.NewReader(bad)) == nil {
			t.Fatal("accepted incomplete data")
		}
	}
	if restoreSnapshot(a.dir, bytes.NewReader(buf.Bytes())) == nil {
		t.Fatal("overwrote volume")
	}
	dir := t.TempDir()
	if err := restoreSnapshot(dir, &buf); err != nil {
		t.Fatal(err)
	}
	b := reopenStorage(t, dir)
	cfg, err := b.config()
	if err != nil || cfg.key != "sample" || b.admin != a.admin || b.vapidPub != a.vapidPub || sqlCount(t, b, "accounts WHERE calendar='kept'") != 1 || sqlCount(t, b, "docs WHERE state='queued'") != 1 || b.storageStatus().Uploads.Files != 1 {
		t.Fatal("missing restored data", err)
	}
}
func TestSnapshotRejectLinks(t *testing.T) {
	for _, path := range []string{"../bad", "cache/games/../../bad", "secrets/unexpected", "/tmp/foo"} {
		if snapshotName(path) {
			t.Fatal("undesired path", path)
		}
	}
	var buf bytes.Buffer
	wr := tar.NewWriter(&buf)
	wr.WriteHeader(&tar.Header{Name: "secrets/vapid", Typeflag: tar.TypeSymlink, Linkname: "/foo"})
	wr.Close()
	if restoreSnapshot(t.TempDir(), &buf) == nil {
		t.Fatal("accepted link")
	}
}
func TestReleaseGate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GENTIAN_RELEASE", "build-a")
	g := newGate(dir)
	h := g.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	check := func(ip, verb string, want int) {
		t.Helper()
		r := httptest.NewRequest(verb, "/api/v1/events", nil)
		r.RemoteAddr = ip + ":9000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(ip, verb, w.Code)
		}
	}
	check("127.0.0.1", "POST", 503)
	check("127.0.0.1", "GET", 200)
	check("192.0.2.1", "GET", 503)
	if err := os.WriteFile(filepath.Join(dir, ".activated"), []byte("build-a"), 0600); err != nil {
		t.Fatal(err)
	}
	if !g.wait(t.Context()) {
		t.Fatal("not activated")
	}
	check("192.0.2.1", "GET", 200)
	t.Setenv("GENTIAN_RELEASE", "build-b")
	if newGate(dir).enabled() {
		t.Fatal("stale marker")
	}
}
