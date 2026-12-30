package main

import (
	"database/sql"
	"testing"
)

func TestDraftTokenMigration(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	storageExec(t, db, "PRAGMA foreign_keys=ON")
	for _, step := range migrations[:11] {
		storageExec(t, db, step)
	}
	storageExec(t, db, "PRAGMA user_version=11")
	a := &App{db: db, origin: "http://localhost:8080"}
	owner := testPlayer(t, a, "player", Prefs{})
	storageExec(t, db, `INSERT INTO assistant_clients VALUES('client','test','[]','none','',1);
		INSERT INTO assistant_grants(id,uid,client,audience,games,writable,created,expires)
		VALUES('grant','player','client','http://localhost:8080/mcp','["ys"]',0,unixepoch(),unixepoch()+3600);
		INSERT INTO assistant_drafts VALUES('expired','grant',0,'{}',0)`)
	raw := token()
	on := true
	body := draftBody{Edit: subscriptionEdit{Game: "ys", Kind: "event", Enable: &on}}
	storageExec(t, db, "INSERT INTO assistant_drafts VALUES(?,'grant',0,?,unixepoch()+600)", raw, pack(body))
	// Reopening a database must never hash a migrated identifier twice.
	for range 2 {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err = upgradeSchema(tx, migrations); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if sqlCount(t, a, "assistant_drafts") != 1 || sqlCount(t, a, "assistant_drafts WHERE token_hash=?", digest(raw)) != 1 {
			t.Fatal("upgrading did not preserve exactly the live token digest")
		}
	}
	path := "me/drafts/" + raw
	if w := call(a, "GET", path, "", "", owner); w.Code != 200 {
		t.Fatal("failed to preview old link", w.Code, w.Body.String())
	}
	for _, want := range []int{200, 404} {
		if w := call(a, "POST", path, `{"approve":true}`, "", owner); w.Code != want {
			t.Fatal("old link approval", w.Code, w.Body.String())
		}
	}
}
