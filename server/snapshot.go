package main

import (
	"archive/tar"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func snapshotName(path string) bool {
	if !fs.ValidPath(path) || strings.Contains(path, "\\") {
		return false
	}
	switch path {
	case "db/" + databaseFile, "secrets/" + masterFile, "secrets/" + adminFile, "secrets/" + vapidFile:
		return true
	}
	kind, _, _ := strings.Cut(path, "/")
	return (kind == "uploads" || kind == "cache") && strings.HasPrefix(path, kind+"/games/")
}

// Use an independent SQLite connection. Never open the full app from a
// running container's backup command: that would requeue active workers.
func snapshot(dir string, out io.Writer) error {
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	s := storage{root}
	f, err := os.CreateTemp(filepath.Dir(s.database()), ".gentian-snapshot-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Close(); err != nil {
		return err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(s.database())}
	db, err := sql.Open("sqlite", u.String()+"?mode=ro&_pragma=busy_timeout(10000)&_pragma=temp_store(MEMORY)")
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err = db.Exec("VACUUM INTO ?", name); err != nil {
		return err
	}
	archive := tar.NewWriter(out)
	add := func(path, src string) error {
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return errors.New("unexpected file type in snapshot")
		}
		if err = archive.WriteHeader(&tar.Header{Name: path, Mode: 0600, Size: st.Size(), ModTime: st.ModTime()}); err != nil {
			return err
		}
		_, err = io.CopyN(archive, f, st.Size())
		return err
	}
	if err = add("db/"+databaseFile, name); err != nil {
		return err
	}
	for _, key := range []string{masterFile, vapidFile, adminFile} {
		st, err := regularFile(s.keyFile(key))
		if err != nil {
			return err
		}
		if st == nil && key == adminFile {
			continue
		}
		if st == nil || st.Size() == 0 {
			return fmt.Errorf("missing secret %s", key)
		}
		if err = add("secrets/"+key, s.keyFile(key)); err != nil {
			return err
		}
	}
	for _, area := range []string{"uploads", "cache"} {
		err = filepath.WalkDir(filepath.Join(root, area), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || strings.HasPrefix(d.Name(), ".gentian-") {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !snapshotName(rel) || !d.Type().IsRegular() {
				return fmt.Errorf("unexpected file in %s", area)
			}
			return add(rel, p)
		})
		if err != nil {
			return err
		}
	}
	if err = archive.WriteHeader(&tar.Header{Name: ".complete", Mode: 0600}); err != nil {
		return err
	}
	return archive.Close()
}

// Only ever import into an empty, disposable volume. Do not extract links,
// arbitrary paths or metadata supplied by an archive.
func restoreSnapshot(dir string, in io.Reader) error {
	contents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(contents) != 0 {
		return errors.New("restore requires an empty data directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	archive := tar.NewReader(in)
	seen := map[string]bool{}
	for {
		h, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if seen[".complete"] || seen[h.Name] || h.Typeflag != tar.TypeReg {
			return errors.New("unexpected archive entry")
		}
		seen[h.Name] = true
		if h.Name == ".complete" && h.Size == 0 {
			continue
		}
		if !snapshotName(h.Name) || h.Size < 1 {
			return errors.New("invalid snapshot file")
		}
		if err = root.MkdirAll(filepath.Dir(h.Name), 0700); err != nil {
			return err
		}
		f, err := root.OpenFile(h.Name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.CopyN(f, archive, h.Size)
		if err == nil {
			err = f.Sync()
		}
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if !h.ModTime.IsZero() {
			if err = root.Chtimes(h.Name, h.ModTime, h.ModTime); err != nil {
				return err
			}
		}
	}
	if !seen[".complete"] || !seen["db/"+databaseFile] || !seen["secrets/"+masterFile] || !seen["secrets/"+vapidFile] {
		return errors.New("incomplete snapshot")
	}
	return nil
}
