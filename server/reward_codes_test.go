package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRewardSourceBoundaries(t *testing.T) {
	at := time.Date(2026, 12, 28, 13, 30, 0, 0, cn).Unix()
	wiki := "===国服===\n{|\n|-\n!兑换码!!来源!!奖励!!服务器!!截止时间\n|-\n| LONGCODE || 常驻兑换码 || {{图标|星琼|60}} || 国服 || 长期有效\n|-\n| SPECIAL1 || 纪念活动 || 燃料 || 通用 || 2027年1月2日\n|-\n| STREAM00 || 前瞻直播 || 燃料 || 国服 || 2027年1月2日\n|-\n| FOREIGN0 || 礼包 || 燃料 || 国际服 || 长期有效\n|}\n===国际服===\n{|\n|-\n| EXTRA111 || 常驻兑换码 || 燃料 || 通用 || 长期有效\n|}"
	hits, err := parseWikiRewards("sr", wiki, codeSource{Key: "bwiki", Community: true}, at)
	if err != nil || len(hits) != 2 || hits[0].Category != permanent || hits[0].Reward != "星琼 × 60" || hits[1].Category != welfare || hits[1].End != "2027-01-02" || !hits[1].Community {
		t.Fatalf("CN table %+v %v", hits, err)
	}
	if _, err := parseWikiRewards("sr", "错误页面", codeSource{}, at); err == nil {
		t.Fatal("unrecognized source counted as success")
	}
	planet := "=== 国服 ===\n{|\n! 兑换码 !! 奖励 !! 有效期\n|-\n| <code>GIFTFIRST</code> || 赠礼 || 未公布\n|-\n| <code>PREVIEW1</code> || 赠礼 || 2027-01-03 10:00\n|}\n| 01-03 || 前瞻直播兑换码到期"
	first, err := parseWikiRewards("planet", planet, codeSource{Community: true}, at)
	if err != nil || len(first) != 1 || first[0].value != "GIFTFIRST" {
		t.Fatal(first, err)
	}
	f := codeFetch{app: testApp(t), game: "roco", at: at}
	parse := func(text string) []rewardHit {
		return f.officialRewards(context.Background(), codeSource{Key: "post-4", At: at}, text, nil)
	}
	for _, bad := range []string{"前瞻直播兑换码：PREVIEW0", "国际服礼包码：ABCD999", "私信领取兑换码：TEST999", "兑换码使用说明", "兑换码：请登录游戏", "兑换码：EXAMPLE1，一人一码", "兑换码：888888"} {
		if out := parse(bad); len(out) > 0 {
			t.Fatal(bad, out)
		}
	}
	got := parse("兑换码：【梦回童年】\n奖励内容：分光水晶x300\n领取时间：12月17日12:00-12月30日24:00")
	if len(got) != 1 || got[0].value != "梦回童年" || got[0].End != "2026-12-31T00:00:00+08:00" || got[0].Category != welfare || got[0].Community {
		t.Fatal(got)
	}
	got = parse("长期有效，礼包码：CodeZero0。活动时间：1月2日 08:00")
	if len(got) != 1 || got[0].Category != permanent || got[0].End != "" {
		t.Fatal(got)
	}
	got = parse("福利码：【第一份礼物】、【第二份礼物】、Gift03、Gift03，请及时兑换。活动有效期：1月2日 08:00")
	if len(got) != 3 || got[2].value != "Gift03" || got[0].End != "" {
		t.Fatal(got)
	}
	// A TapTap list alone is insufficient. The detail author must be the game.
	author := "99999"
	f.app.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/app/188212/topic" {
			return reply(200, `<a class="tap-router moment-article__link" href="/moment/123?group_id=22">魔法快报</a>`), nil
		}
		return reply(200, `<script type="application/ld+json">{"@type":"DiscussionForumPosting","url":"https://www.taptap.cn/moment/123","datePublished":"2026-12-28T10:00:00+08:00","author":{"url":"https://www.taptap.cn/app/`+author+`"},"text":"兑换码：【梦回童年】"}</script>`), nil
	})
	if list, e := f.tapRewards(context.Background()); e != nil || len(list) != 0 {
		t.Fatal(list, e)
	}
	author = "188212"
	if list, e := f.tapRewards(context.Background()); e != nil || len(list) != 1 || list[0].value != "梦回童年" {
		t.Fatal(list, e)
	}
}

func TestRewardBatchByCategory(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.org")
	a := testApp(t)
	at := now() - 120
	end := time.Unix(at+4200, 0).In(cn).Format(time.RFC3339)
	each := &codeRule{Mode: "each"}
	for id, rule := range map[string]Rule{
		"live":      {Codes: each},
		"permanent": {Permanent: each},
		"welfare":   {Welfare: &codeRule{Mode: "each", Deadline: true, Calendar: true}},
		"marked":    {Welfare: each},
		"paused":    {Welfare: each},
		"cancel":    {Welfare: each},
		"both":      {Permanent: each, Welfare: each},
	} {
		p := Prefs{Email: true, Games: map[string]Rule{"ys": rule}}
		if !p.valid() {
			t.Fatal(id)
		}
		if _, e := a.db.Exec("INSERT INTO accounts(id,created,email,prefs) VALUES(?,unixepoch(),?,?)", id, id+"@example.org", pack(p)); e != nil {
			t.Fatal(e)
		}
	}
	hit := func(value, category string, wiki bool) rewardHit {
		s := codeSource{Key: "post-" + value, At: at, Category: category}
		if category == welfare {
			s.End = end
		}
		if wiki {
			s.Key = "bwiki"
			s.At = 0
			s.Community = true
		}
		return rewardHit{value, s}
	}
	save := func(sec int64, feeds ...rewardFeed) {
		t.Helper()
		if err := a.saveRewards("ys", feeds, at+sec); err != nil {
			t.Fatal(err)
		}
	}
	save(-10, rewardFeed{name: "bwiki", hits: []rewardHit{hit("OLDGIFT", permanent, true)}}, rewardFeed{name: "miyoushe", failed: true})
	save(0, rewardFeed{name: "miyoushe", hits: []rewardHit{hit("OLDPOST", welfare, false)}})
	if sqlCount(t, a, "code_jobs") != 0 {
		t.Fatal("bootstrap sent historical codes")
	}
	save(2, rewardFeed{name: "bwiki", success: at - 10, hits: []rewardHit{hit("WIKI123", welfare, true), hit("WIKIFOREVER", permanent, true), hit("MULTIPLE", welfare, true)}})
	save(8, rewardFeed{name: "miyoushe", success: at, hits: []rewardHit{hit("POST123", welfare, false), hit("OFFICIALFOREVER", permanent, false), hit("MULTIPLE", welfare, false)}})
	if count := sqlCount(t, a, "code_jobs"); count != 7 {
		t.Fatalf("expected 5 welfare + 2 permanent jobs, got %d", count)
	}
	get := func(value string) codeDrop {
		t.Helper()
		list, err := loadDrops(a.db, "WHERE id=?", rewardID("ys", value))
		if err != nil || len(list) != 1 {
			t.Fatal(value, list, err)
		}
		return list[0]
	}
	multi := get("MULTIPLE")
	if len(multi.Sources) != 2 || multi.Sources[0].Community || multi.sourceLabel() != "官方与社区" || multi.Revision != 2 {
		t.Fatal(multi)
	}
	if _, err := a.db.Exec("INSERT INTO code_marks VALUES('marked',?)", multi.Codes[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec("INSERT INTO paused_notifications VALUES('paused'); UPDATE accounts SET prefs='{}' WHERE id='cancel'"); err != nil {
		t.Fatal(err)
	}
	save(10, rewardFeed{name: "bwiki", success: at, hits: []rewardHit{hit("MULTIPLE", welfare, true)}}, rewardFeed{name: "miyoushe", failed: true})
	if d := get("MULTIPLE"); d.Revision != 2 || d.Checked != at+10 || d.Codes[0].ID != multi.Codes[0].ID || d.End != end {
		t.Fatal(d)
	}
	sent := map[string][]string{}
	a.mail = func(_ context.Context, _ smtpConfig, to string, m mailMessage) error {
		id, _, _ := strings.Cut(to, "@")
		sent[id] = append(sent[id], m.Text)
		return nil
	}
	dispatch := func(sec int64) {
		all, err := targets(a.db)
		if err != nil {
			t.Fatal(err)
		}
		a.dispatchAt(context.Background(), all, time.Unix(at+sec, 0), deliverNow)
	}
	dispatch(61)
	if len(sent) != 0 {
		t.Fatal("premature send")
	}
	dispatch(63)
	dispatch(64)
	if len(sent) != 4 || len(sent["welfare"]) != 1 || len(sent["permanent"]) != 1 || len(sent["both"]) != 1 || len(sent["marked"]) != 1 {
		t.Fatal(sent)
	}
	for _, part := range []string{"WIKIFOREVER", "OFFICIALFOREVER", "WIKI123", "POST123", "MULTIPLE", "/codes?category=permanent", "/codes?category=welfare"} {
		if !strings.Contains(sent["both"][0], part) {
			t.Fatalf("merged reward email missing %q: %s", part, sent["both"][0])
		}
	}
	for id, parts := range map[string][]string{
		"permanent": {"WIKIFOREVER", "OFFICIALFOREVER", "常驻兑换码", "社区整理", "官方发布"},
		"welfare":   {"POST123", "WIKI123", "MULTIPLE", "官方与社区", "社区整理", "官方发布", "活动福利码", "/codes?category=welfare"},
	} {
		for _, part := range parts {
			if !strings.Contains(sent[id][0], part) {
				t.Fatalf("%s missing %s: %s", id, part, sent[id][0])
			}
		}
	}
	if strings.Contains(sent["marked"][0], "MULTIPLE") || strings.Contains(sent["welfare"][0], "前瞻") || strings.Contains(sent["welfare"][0], "OLDPOST") {
		t.Fatal(sent)
	}
	pendingBefore := sqlCount(t, a, "code_jobs")
	save(100, rewardFeed{name: "miyoushe", success: at, hits: []rewardHit{hit("WIKI123", welfare, false)}})
	if d := get("WIKI123"); d.sourceLabel() != "官方与社区" || sqlCount(t, a, "code_jobs") != pendingBefore {
		t.Fatal("source upgrade resent code", d)
	}
	dispatch(601)
	dispatch(602)
	if len(sent["welfare"]) != 2 || !strings.Contains(sent["welfare"][1], "POST123") || !strings.Contains(sent["welfare"][1], "WIKI123") || len(sent["both"]) != 1 {
		t.Fatal("same deadline should be grouped", sent)
	}
	if !get("OLDGIFT").active(at+120*daySeconds) || get("MULTIPLE").active(at+4200) {
		t.Fatal("invalid lifetime")
	}
	if w := call(a, "GET", "admin/code-drops?game=ys&group=live", "", a.admin); w.Code != 200 || strings.Contains(w.Body.String(), "WIKI123") {
		t.Fatal(w.Body.String())
	}
	if w := call(a, "GET", "code-drops/"+multi.ID, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"community":true`) || strings.Contains(w.Body.String(), "marked") {
		t.Fatal(w.Body.String())
	}
}

func TestRewardSubscriptionIsolation(t *testing.T) {
	yes, no := true, false
	p := Prefs{Games: map[string]Rule{"ys": {Codes: &codeRule{Mode: "first", Deadline: true, Calendar: true}}}}
	d := codeDrop{Game: "ys", Category: welfare, ID: rewardID("ys", "GiftCode"), End: time.Now().Add(time.Hour).Format(time.RFC3339), Codes: []giftCode{{Value: "GiftCode"}}}
	if p.dropPrefs(d).any() {
		t.Fatal("live setting leaked")
	}
	events := projectDrops(nil, []codeDrop{d})
	if len(events) != 1 || events[0].CodeCategory != welfare || strings.Contains(calendarBody(events, p, ""), "BEGIN:VEVENT") {
		t.Fatal(events)
	}
	apply := func(cat string, on *bool, calendar *bool) error {
		_, err := (draftBody{Edit: subscriptionEdit{Game: "ys", Kind: "code", Category: cat, Enable: on, Calendar: calendar}}).apply(p, nil)
		return err
	}
	if apply(permanent, &yes, nil) != nil || apply(welfare, &yes, &yes) != nil || !p.valid() || !p.dropPrefs(d).Calendar {
		t.Fatal(p)
	}
	if !strings.Contains(calendarBody(events, p, ""), "BEGIN:VEVENT") {
		t.Fatal("missing welfare calendar")
	}
	if apply(welfare, &no, nil) != nil || p.Games["ys"].Welfare != nil || p.Games["ys"].Permanent.Mode != "each" || p.Games["ys"].Codes.Mode != "first" {
		t.Fatal(p)
	}
	if apply("community", &yes, nil) == nil {
		t.Fatal("source is not a subscription category")
	}
	for _, bad := range []Rule{{Permanent: &codeRule{Mode: "each", Deadline: true}}, {Welfare: &codeRule{Mode: "first"}}, {Permanent: &codeRule{Mode: "off", Calendar: true}}} {
		if (Prefs{Games: map[string]Rule{"ys": bad}}).valid() {
			t.Fatal("invalid subscription", bad)
		}
	}
}

func TestRewardMovedToBroadcast(t *testing.T) {
	a := testApp(t)
	at := now()
	h := rewardHit{"BROADCAST01", codeSource{Key: "bwiki", Community: true, Category: welfare}}
	importWiki := func() {
		if err := a.saveRewards("ys", []rewardFeed{{name: "bwiki", hits: []rewardHit{h}}}, at); err != nil {
			t.Fatal(err)
		}
	}
	importWiki()
	drops, err := recentDrops(a.db, at)
	if err != nil || len(drops) != 1 {
		t.Fatal(err, drops)
	}
	old := drops[0]
	if _, _, err = a.saveObservations("ys", []codeObservation{sampleBatch(at, h.value, "BROADCAST02")}, at); err != nil {
		t.Fatal(err)
	}
	importWiki()
	drops, err = recentDrops(a.db, at)
	if err != nil || len(drops) != 1 || drops[0].Category != "" || drops[0].Codes[0].ID != old.Codes[0].ID {
		t.Fatal(err, drops)
	}
	if w := call(a, "GET", "code-drops/"+old.ID, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), drops[0].ID) {
		t.Fatal(w.Body.String())
	}
}

func TestRewardFeedControlsAndFallback(t *testing.T) {
	a := testApp(t)
	for _, game := range games {
		status, err := a.rewardStatus(game.ID)
		if err != nil || !status.Enabled {
			t.Fatal(game.ID, err, status)
		}
	}
	if w := call(a, "PUT", "admin/games/roco/rewards", `{"enabled":false}`, a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	doc := Document{ID: "roco-1", Game: "roco", Title: "官方赠礼", Text: "兑换码：WELCOMECODE"}
	if err := a.ingest(findGame("roco"), []Document{doc}); err != nil {
		t.Fatal(err)
	}
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "www.taptap.cn" {
			t.Fatal(r.URL.Host)
		}
		return reply(200, `<meta name="aliyun_waf_aa">`), nil
	})
	if err := a.rewardSync(context.Background(), "roco", false); err != nil || sqlCount(t, a, "code_drops") != 0 {
		t.Fatal("disabled", err)
	}
	if err := a.rewardSync(context.Background(), "roco", true); err != nil {
		t.Fatal(err)
	}
	status, err := a.rewardStatus("roco")
	if err != nil || status.Enabled || status.Success == 0 || !strings.Contains(status.Note, "访问验证") {
		t.Fatal(status, err)
	}
	drops, err := recentDrops(a.db, now())
	if err != nil || len(drops) != 1 || drops[0].Codes[0].Value != "WELCOMECODE" || drops[0].Category != welfare {
		t.Fatal(err, drops)
	}
	if w := call(a, "POST", "admin/games/ys/rewards/sync", "", a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := call(a, "POST", "admin/games/ys/rewards/sync", "", a.admin); w.Code != 409 {
		t.Fatal(w.Body.String())
	}
	if w := call(a, "POST", "admin/games/ys/codes/sync", "", a.admin); w.Code != 200 {
		t.Fatal("live refresh blocked")
	}
}

func TestRewardAISwitches(t *testing.T) {
	a := reviewFixture(t, nil, nil)
	at := now()
	f := codeFetch{app: a, game: "ys", at: at}
	count := 0
	a.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(body), "官方公告") {
			t.Fatal("wrong prompt")
		}
		count++
		return reviewReply(`{"codes":["TestGift9","GUESSED"],"deadline":""}`), nil
	})
	for i, flags := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
		cfg, err := a.config()
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && (cfg.PermanentAI || cfg.WelfareAI) {
			t.Fatal("AI must be opt-in")
		}
		cfg.PermanentAI, cfg.WelfareAI = flags[0], flags[1]
		if w := call(a, "PUT", "admin/config", pack(patch{Config: cfg}), a.admin); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		for j, kind := range []string{permanent, welfare} {
			for _, community := range []bool{false, true} {
				o := codeObservation{codeSource: codeSource{Category: kind, Community: community, Key: "source", At: at}}
				start := count
				f.enrich(context.Background(), &o, "兑换码 说明：TestGift9", nil)
				expected := 0
				if flags[j] && !community {
					expected = 1
				}
				if count-start != expected || len(o.Codes) != expected || expected == 1 && o.Codes[0].Value != "TestGift9" {
					t.Fatal(flags, kind, community, count-start, o)
				}
			}
		}
	}
	if w := call(a, "GET", "admin/status", "", a.admin); w.Code != 200 || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), `"rewards"`) {
		t.Fatal(w.Body.String())
	}
}
