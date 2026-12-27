package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func storageExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func reopenStorage(t *testing.T, dir string) *App {
	t.Helper()
	a, err := openApp(dir, "http://localhost:8080")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

func TestStorageLayoutAndCacheRestore(t *testing.T) {
	t.Setenv("ADMIN_TOKEN", "")
	dir := filepath.Join(t.TempDir(), "运行数据 #1 ? lite")
	a := reopenStorage(t, dir)
	raw, err := readAdminToken(dir)
	if err != nil || strings.TrimSpace(string(raw)) != a.admin {
		t.Fatal("admin CLI did not follow the data directory", err)
	}
	for _, path := range []string{"db", "secrets", "cache", "uploads", "db/gentian.sqlite", "db/gentian.sqlite-wal", "db/gentian.sqlite-shm", "secrets/admin-token", "secrets/master-key", "secrets/vapid"} {
		info, err := os.Stat(filepath.Join(dir, path))
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("missing or public file %s: %v", path, err)
		}
	}
	if err = a.verifyStorage(); err != nil {
		t.Fatal(err)
	}
	for _, custom := range []bool{true, false} {
		img, err := a.prepareArt([]byte(sampleArt(t, 76, 76, 100)), "icon", false)
		if err != nil {
			t.Fatal(err)
		}
		if err = a.saveArt("ys", "icon", custom, img); err != nil {
			t.Fatal(err)
		}
	}
	storageExec(t, a.db, "INSERT INTO art_sync VALUES('ys',0,1,'|','',9999999999,0,'')")
	s := a.storageStatus()
	if s.Cache.Files != 1 || s.Uploads.Files != 1 || s.Root != dir || s.Database == 0 {
		t.Fatal(s)
	}
	if strings.Contains(call(a, "GET", "games", "", "").Body.String(), dir) {
		t.Fatal("private path exposed")
	}
	if err = a.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(a.artPath(artKey{"ys", "icon", false})); err != nil {
		t.Fatal(err)
	}
	b := reopenStorage(t, dir)
	var retry int64
	if err = b.db.QueryRow("SELECT retry FROM art_sync WHERE game='ys'").Scan(&retry); err != nil || retry != 0 {
		t.Fatal(retry, err)
	}
	if !publicArt(t, b, "ys").Icon.Custom || b.storageStatus().Cache.Files != 0 {
		t.Fatal("cache reset lost independent upload")
	}
	if err = b.resetCustom("ys", "icon"); err != nil {
		t.Fatal(err)
	}
	if publicArt(t, b, "ys").Icon.URL != "" {
		t.Fatal("did not fall back to built-in icon")
	}
}

func TestStoragePreflight(t *testing.T) {
	for _, kind := range []string{"missing master", "missing vapid", "orphan WAL", "key symlink", "wrong master"} {
		t.Run(kind, func(t *testing.T) {
			a := testApp(t)
			storageExec(t, a.db, "INSERT INTO config VALUES(1,?,?,1)", pack(defaults()), a.seal("test-only"))
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(a.db.Close())
			switch kind {
			case "missing master":
				must(os.Remove(a.keyFile(masterFile)))
			case "missing vapid":
				must(os.Remove(a.keyFile(vapidFile)))
			case "orphan WAL":
				must(os.Remove(a.database()))
				must(os.WriteFile(a.database()+"-wal", []byte("unmatched"), 0600))
			case "key symlink":
				must(os.Remove(a.keyFile(adminFile)))
				must(os.Symlink(a.keyFile(masterFile), a.keyFile(adminFile)))
				if _, err := readAdminToken(a.dir); err == nil {
					t.Fatal("token reader followed symlink")
				}
			case "wrong master":
				must(os.WriteFile(a.keyFile(masterFile), []byte(token()), 0600))
			}
			if b, err := openApp(a.dir, a.origin); err == nil {
				b.db.Close()
				t.Fatal("invalid storage accepted")
			}
			if kind == "missing master" || kind == "missing vapid" {
				name := masterFile
				if kind == "missing vapid" {
					name = vapidFile
				}
				if _, err := os.Stat(a.keyFile(name)); !os.IsNotExist(err) {
					t.Fatal("missing key silently regenerated")
				}
			}
		})
	}
}

func TestFreshDatabaseWithExistingSecrets(t *testing.T) {
	a := testApp(t)
	if err := a.ingest(games[0], []Document{notice()}); err != nil {
		t.Fatal(err)
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "secrets"), os.DirFS(filepath.Join(a.dir, "secrets"))); err != nil {
		t.Fatal(err)
	}
	if _, err := readAdminToken(filepath.Join(root, "secrets")); !os.IsNotExist(err) {
		t.Fatal("token must only be read from the configured secrets directory")
	}
	b := reopenStorage(t, root)
	if b.admin != a.admin || b.vapidPub != a.vapidPub || !bytes.Equal(b.key, a.key) {
		t.Fatal("secrets replaced on initialization")
	}
	if sqlCount(t, b, "docs") != 0 || sqlCount(t, b, "config") != 0 || sqlCount(t, b, "paused_games") != 0 {
		t.Fatal("database is not empty")
	}
	cfg, err := b.config()
	if err != nil || !cfg.Enabled || !cfg.CrossCheck || cfg.HasKey {
		t.Fatal("unexpected AI defaults", err)
	}
}
