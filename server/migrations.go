package main

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

var buildVersion = "dev"

// The first production schema is immutable. Each subsequent step has a
// contiguous number and runs in the same transaction as user_version.
//
//go:embed schema.sql migrations/*.sql
var schemaFiles embed.FS

var migrations = loadSteps(schemaFiles)

func loadSteps(files fs.FS) []string {
	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil {
		panic(err)
	}
	var steps []string
	for i, name := range append([]string{"schema.sql"}, names...) {
		if i > 0 && !strings.HasPrefix(name, fmt.Sprintf("migrations/%03d_", i+1)) {
			panic("migration out of sequence: " + name)
		}
		content, err := fs.ReadFile(files, name)
		if err != nil || len(content) == 0 {
			panic("unreadable migration: " + name)
		}
		steps = append(steps, string(content))
	}
	return steps
}

type schemaReader interface {
	Query(string, ...any) (*sql.Rows, error)
}

func schemaObjects(q schemaReader) ([]string, error) {
	rows, err := q.Query(`SELECT type,name,sql FROM sqlite_schema
        WHERE substr(name,1,7)<>'sqlite_' ORDER BY type,name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var objects []string
	for rows.Next() {
		var kind, name, ddl string
		if err = rows.Scan(&kind, &name, &ddl); err != nil {
			return nil, err
		}
		objects = append(objects, kind+":"+name+":"+ddl)
	}
	return objects, rows.Err()
}

// Compare against a clean replay. A successful quick_check alone cannot
// distinguish a valid database from one missing an application table.
func upgradeSchema(tx *sql.Tx, steps []string) error {
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(steps) {
		return fmt.Errorf("unsupported database version %d (expected at most %d)", version, len(steps))
	}
	actual, err := schemaObjects(tx)
	if err != nil {
		return err
	}
	// The current /data installation predates version numbering. Only the
	// exact initial schema can be assigned version 1 without executing DDL.
	if version == 0 && len(actual) > 0 {
		version = 1
	}
	ref, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return err
	}
	defer ref.Close()
	ref.SetMaxOpenConns(1)
	for i, step := range steps {
		if _, err = ref.Exec(step); err != nil {
			return fmt.Errorf("invalid migration %d: %w", i+1, err)
		}
		if i+1 == version {
			want, err := schemaObjects(ref)
			if err != nil {
				return err
			}
			if !slices.Equal(actual, want) {
				return fmt.Errorf("database schema does not match version %d, refusing to write", version)
			}
		}
		if i >= version {
			if _, err = tx.Exec(step); err != nil {
				return fmt.Errorf("migration %d: %w", i+1, err)
			}
			// SQLite has no built-in SHA-256. Convert the draft keys with
			// the same digest function used by the HTTP handlers.
			if i+1 == 12 {
				if err = hashDraftTokens(tx); err != nil {
					return fmt.Errorf("migration 12: %w", err)
				}
			}
		}
	}
	want, err := schemaObjects(ref)
	if err != nil {
		return err
	}
	actual, err = schemaObjects(tx)
	if err != nil {
		return err
	}
	if !slices.Equal(actual, want) {
		return errors.New("unexpected database structure after migration")
	}
	_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", len(steps)))
	return err
}

func hashDraftTokens(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT token_hash FROM assistant_drafts")
	if err != nil {
		return err
	}
	defer rows.Close()
	var tokens []string
	for rows.Next() {
		var token string
		if err = rows.Scan(&token); err != nil {
			return err
		}
		tokens = append(tokens, token)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, token := range tokens {
		if _, err = tx.Exec("UPDATE assistant_drafts SET token_hash=? WHERE token_hash=?", digest(token), token); err != nil {
			return err
		}
	}
	return nil
}
