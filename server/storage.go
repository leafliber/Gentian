package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The Docker volume and the local development directory share one layout.
// Only this package's storage helpers construct paths for mutable files.
const (
	databaseFile = "gentian.sqlite"
	adminFile    = "admin-token"
	masterFile   = "master-key"
	vapidFile    = "vapid"
)

type storage struct{ dir string }

func (s storage) database() string           { return filepath.Join(s.dir, "db", databaseFile) }
func (s storage) keyFile(name string) string { return filepath.Join(s.dir, "secrets", name) }

func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("expected a private directory at %s", path)
	}
	if st.Mode().Perm() != 0700 {
		return os.Chmod(path, 0700)
	}
	return nil
}

// Never adopt a symlink, device or directory as a database, key or image.
func regularFile(path string) (os.FileInfo, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file at %s", path)
	}
	return st, nil
}

func readAdminToken(dir string) ([]byte, error) {
	path := (storage{dir}).keyFile(adminFile)
	if _, err := regularFile(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

var sqliteSidecars = []string{"-wal", "-shm", "-journal"}

func prepareStorage(dir string) (storage, error) {
	root, err := filepath.Abs(dir)
	s := storage{root}
	if err != nil {
		return s, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return s, err
	}
	for _, name := range []string{"db", "secrets", "uploads", "uploads/games", "cache", "cache/games"} {
		if err = privateDir(filepath.Join(root, name)); err != nil {
			return s, err
		}
	}
	db, err := privateFile(s.database())
	if err != nil {
		return s, err
	}
	for _, suffix := range sqliteSidecars {
		present, err := privateFile(s.database() + suffix)
		if err != nil {
			return s, err
		}
		if present && !db {
			return s, fmt.Errorf("unmatched SQLite %s, restore a complete backup", suffix)
		}
	}
	for _, name := range []string{masterFile, vapidFile, adminFile} {
		present, err := privateFile(s.keyFile(name))
		if err != nil {
			return s, err
		}
		if db && name != adminFile && !present {
			return s, fmt.Errorf("existing database is missing %s, restore the matching secrets before starting", name)
		}
	}
	return s, nil
}

// Check existing files before SQLite opens them or any secrets are generated.
func privateFile(path string) (bool, error) {
	st, err := regularFile(path)
	if err != nil || st == nil {
		return false, err
	}
	if st.Mode().Perm() != 0600 {
		err = os.Chmod(path, 0600)
	}
	return true, err
}

func (s storage) secret(name string, generate func() string) (string, error) {
	path := s.keyFile(name)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		value := generate()
		if value == "" {
			return "", errors.New("empty secret")
		}
		return value, writePrivate(path, []byte(value+"\n"), 0)
	}
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(data))
	if len(value) < 32 {
		return "", fmt.Errorf("invalid secret file %s", name)
	}
	return value, nil
}

// Temporary files always live next to the destination, including in scratch
// containers. A failed write cannot truncate the last good file.
func writePrivate(path string, data []byte, modified int64) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".gentian-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	_, err = f.Write(data)
	if err == nil && modified > 0 {
		at := time.Unix(modified, 0)
		err = os.Chtimes(temp, at, at)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(temp, path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (a *App) openStorage() error {
	// Pre-create with private permissions. SQLite uses the same mode for WAL.
	f, err := os.OpenFile(a.database(), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(a.database())}
	// Apply settings to every pooled connection, including replacements.
	db, err := sql.Open("sqlite", uri.String()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=temp_store(MEMORY)")
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	a.db = db
	if err = a.initializeStorage(); err == nil {
		err = a.loadArtwork()
	}
	if err != nil {
		db.Close()
	}
	return err
}

func (a *App) initializeStorage() error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = upgradeSchema(tx, migrations); err != nil {
		return err
	}
	// Interrupted tasks return to the queue only after the schema matches.
	if _, err = tx.Exec("UPDATE docs SET state='queued',updated=unixepoch(),retry=0,note='服务重启，恢复未完成的解析' WHERE state='processing'"); err != nil {
		return err
	}
	// Refuse to start workers with a mismatched backup of the master key.
	var encrypted string
	err = tx.QueryRow("SELECT secret FROM config WHERE id=1").Scan(&encrypted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if encrypted != "" {
		if _, err = a.unseal(encrypted); err != nil {
			return errors.New("cannot decrypt AI settings, restore the matching master-key")
		}
	}
	smtp, err := a.loadSMTP(tx)
	if err != nil {
		return err
	}
	if err = checkDatabase(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	a.smtp.Store(&smtp)
	return nil
}

func (a *App) verifyStorage() error { return checkDatabase(a.db) }

func checkDatabase(db interface{ QueryRow(string, ...any) *sql.Row }) error {
	var check string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return errors.New("SQLite quick_check failed")
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("SQLite found %d broken references", count)
	}
	return nil
}

type storageUsage struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}
type storageReport struct {
	Schema   int          `json:"schema"`
	Build    string       `json:"build"`
	Root     string       `json:"root"`
	Database int64        `json:"database"`
	Sidecars int64        `json:"sidecars"`
	Uploads  storageUsage `json:"uploads"`
	Cache    storageUsage `json:"cache"`
}

func (a *App) storageStatus() storageReport {
	out := storageReport{Root: a.dir, Schema: len(migrations), Build: buildVersion}
	if st, err := os.Stat(a.database()); err == nil {
		out.Database = st.Size()
	}
	for _, suffix := range sqliteSidecars {
		if st, err := os.Stat(a.database() + suffix); err == nil {
			out.Sidecars += st.Size()
		}
	}
	a.artMu.RLock()
	defer a.artMu.RUnlock()
	for k, file := range a.artIndex {
		use := &out.Cache
		if k.custom {
			use = &out.Uploads
		}
		use.Files++
		use.Bytes += file.size
	}
	return out
}
