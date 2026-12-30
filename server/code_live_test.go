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

// Only reads public sources. A temporary app has no AI key or recipients.
func TestPublicRewardFeeds(t *testing.T) {
	if os.Getenv("GENTIAN_TEST_REWARD_FEEDS") != "1" {
		t.Skip("requires public network")
	}
	a := testApp(t)
	for _, g := range games {
		t.Run(g.ID, func(t *testing.T) {
			if tapGames[g.ID] != "" {
				docs, err := g.collect(context.Background(), a.media, g)
				if err != nil {
					t.Fatal(err)
				}
				if err = a.ingest(g, docs); err != nil {
					t.Fatal(err)
				}
			}
			if err := a.rewardSync(context.Background(), g.ID, true); err != nil {
				t.Fatal(err)
			}
			status, err := a.rewardStatus(g.ID)
			var failed int
			if e := a.db.QueryRow("SELECT count(*) FROM reward_feeds WHERE game=? AND feed!='taptap' AND failures>0", g.ID).Scan(&failed); e != nil {
				t.Fatal(e)
			}
			if err != nil || failed > 0 || status.Success == 0 {
				t.Errorf("sync: %+v %v", status, err)
			}
			drops, err := recentDrops(a.db, now())
			if err != nil {
				t.Fatal(err)
			}
			t.Log(status.Note)
			for _, d := range drops {
				if d.Game == g.ID {
					t.Log(d.Category, d.sourceLabel(), d.Codes[0].Value, d.Codes[0].Reward, d.End)
				}
			}
		})
	}
}
