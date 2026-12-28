package main

import (
	"context"
	"os"
	"testing"
)

// Explicit smoke test against public posts, with a fresh database, no
// subscriptions, no user credentials and no dependence on fixed versions.
func TestOfficialCodeFeeds(t *testing.T) {
	if os.Getenv("GENTIAN_TEST_CODE_FEEDS") != "1" {
		t.Skip("requires public network")
	}
	a := testApp(t)
	for _, game := range codeGames {
		t.Run(game, func(t *testing.T) {
			if e := a.codeSync(context.Background(), game, true); e != nil {
				t.Fatal(e)
			}
			st, e := a.codeStatus(game)
			if e != nil || st.Success == 0 {
				t.Fatalf("%v %+v", e, st)
			}
			rows, e := loadDrops(a.db, "WHERE game=?", game)
			if e != nil {
				t.Fatal(e)
			}
			t.Log(st.Note)
			for _, d := range rows {
				t.Logf("v%s %s -> %s codes=%d sources=%d", d.Version, d.Start, d.End, len(d.Codes), len(d.Sources))
			}
		})
	}
}
