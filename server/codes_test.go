package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func sampleBatch(at int64, values ...string) codeObservation {
	o := codeObservation{Version: "7.3", codeSource: codeSource{Key: "live-show", At: at, Label: "原神7.3前瞻"}}
	for _, value := range values {
		o.Codes = append(o.Codes, giftCode{Value: value, Released: at})
	}
	return o
}

func saveBatch(t *testing.T, a *App, at int64, obs ...codeObservation) codeDrop {
	t.Helper()
	if _, _, err := a.saveObservations("ys", obs, at); err != nil {
		t.Fatal(err)
	}
	drops, e := loadDrops(a.db, "WHERE game=?", "ys")
	if e != nil || len(drops) != 1 {
		t.Fatalf("drops=%+v %v", drops, e)
	}
	return drops[0]
}

func TestCodeRevisionsAndCalendar(t *testing.T) {
	a := testApp(t)
	at := now()
	dt := time.Unix(at, 0).In(cn)
	start := dt.Format(time.RFC3339)
	end := dt.Add(time.Hour * 24).Format(time.RFC3339)
	preview := codeObservation{Version: "7.3", codeSource: codeSource{Key: "post-a", At: at - 86400, Start: start}}
	first := sampleBatch(at, "示例口令一号", "000B0b")
	last := codeObservation{Version: "7.3", codeSource: codeSource{Key: "post-b", At: at + 600, End: end}}
	d := saveBatch(t, a, at, preview, first)
	if len(d.Codes) != 2 || d.End != "" || d.Start != start || d.Codes[1].Value != "000B0b" {
		t.Fatal(d)
	}
	for _, o := range []codeObservation{first, sampleBatch(at)} {
		d = saveBatch(t, a, at+30, o)
		if d.Revision != 1 || len(d.Codes) != 2 || d.Codes[0].Revoked {
			t.Fatalf("repeat or empty response changed the campaign: %+v", d)
		}
	}
	extra := sampleBatch(at, "000B0b", "新的一条口令")
	d = saveBatch(t, a, at+600, extra, last)
	if len(d.Codes) != 3 || d.Revision != 2 || d.End != end || d.Codes[0].Revoked {
		t.Fatal(d)
	}
	events := projectDrops([]Event{{Game: "ys", Title: "7.3 版本前瞻", ID: "existing", Kind: "live", Start: start}}, []codeDrop{d})
	if len(events) != 2 || !events[0].owns(d.ID+"-live") || events[0].ID != "existing" || events[0].End != "" || events[0].Drop != d.ID {
		t.Fatal(events)
	}
	sub := Prefs{Games: map[string]Rule{"ys": {Types: []string{}, Codes: &codeRule{Mode: "off", Deadline: true, Calendar: true}}}, CalendarAlarms: true}
	if !sub.valid() {
		t.Fatal("code-only subscription rejected")
	}
	if body := calendarBody(events, sub, a.origin); strings.Count(body, "BEGIN:VEVENT") != 1 || !strings.Contains(body, "UID:"+d.ID+"@") || !strings.Contains(body, "-PT60M") || strings.Contains(body, "000B0b") {
		t.Fatal(body)
	}
	sub.CalendarMode = "start"
	if strings.Contains(calendarBody(events, sub, ""), "BEGIN:VEVENT") {
		t.Fatal("unexpected start")
	}
	sub.CalendarMode = "end"
	sub.DropRules = map[string]codeRule{d.ID: {Mode: "off"}}
	if strings.Contains(calendarBody(events, sub, ""), "BEGIN:VEVENT") {
		t.Fatal("per-show opt out ignored")
	}
	last.End = dt.Add(time.Hour * 26).Format(time.RFC3339)
	updated := saveBatch(t, a, at+700, last)
	if updated.ID != d.ID || updated.End != last.End || updated.Revision != 3 {
		t.Fatal(updated)
	}
	other := last
	other.Key = "post-conflict"
	other.End = end
	conflict := saveBatch(t, a, at+800, other)
	if !conflict.Conflict || conflict.End != "" {
		t.Fatal("conflicting expiry accepted")
	}
	other.End = last.End
	other.Withdrawn = true
	removed := saveBatch(t, a, at+900, other)
	if removed.available(at+900) || !removed.deadline().Cancelled || removed.Conflict {
		t.Fatal("withdrawal ignored", removed)
	}
	if sqlCount(t, a, "code_history") != 5 {
		t.Fatal("incorrect revision history")
	}
}

func TestOfficialPostsAndDeadline(t *testing.T) {
	at := time.Date(2026, 12, 30, 19, 30, 0, 0, cn).Unix()
	for _, tc := range []struct {
		body, end string
		n         int
	}{
		{"本次特别节目兑换码（星琼*300）：\n0EBJM6NXLB28\n6WTK4PNELT45\n01234ABC\n*兑换码将于2027年1月1日 00:00:00失效", "2027-01-01T00:00:00+08:00", 3},
		{"前瞻通讯兑换码：【THEDAWN】、【BLOOMING】、【THEDAWN】请查收，兑换码有效期至1月2日23:59。", "2027-01-02T23:59:00+08:00", 2},
		{"兑换码将于1月2日失效", "2027-01-02", 0},
		{"发放兑换码福利！版本将于2027年1月3日开启。", "", 0},
		{"一次性兑换码：ABCDEF0123", "", 0},
		{"兑换码：【2027-01-02】 【点击领取】\nhttps://example.invalid/NOTACODE", "", 0},
		{"兑换码公布后，活动截止时间为2027年1月9日。", "", 0},
	} {
		o := sampleBatch(at)
		codeText(&o, tc.body)
		if o.End != tc.end || len(o.Codes) != tc.n {
			t.Errorf("%s -> %+v", tc.body, o)
		}
	}
	if programmeStart("节目将于12月30日（周三）19:30开启", "2026-12-20") != "2026-12-30T19:30:00+08:00" || codeVersion("原神7.3前瞻") != "7.3" {
		t.Fatal("missed preview")
	}
	if codeWait(at, []codeDrop{{Anchor: at + 650}}) != 50 || codeWait(at, []codeDrop{{Anchor: at}}) != 60 || codeWait(at, []codeDrop{{Anchor: at - 9000}}) != 600 || codeWait(at, nil) != 1800 {
		t.Fatal("scheduling window")
	}
}

func TestCodeNotificationsAndMarks(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.org")
	a := testApp(t)
	// Delivery has a simulated clock. Keep all three batches (through +108s)
	// in the past for the HTTP handlers, which use the real wall clock.
	at := now() - 120
	ctx := context.Background()
	for id, mode := range map[string]string{"first": "first", "each": "each", "marked": "each", "pause": "each", "cancel": "each", "legacy": "off"} {
		p := Prefs{Games: map[string]Rule{"ys": {Types: []string{"live"}}}, Email: true}
		if mode != "off" {
			p.Games["ys"] = Rule{Codes: &codeRule{Mode: mode, Deadline: true, Calendar: true}, Types: []string{}}
		}
		if _, e := a.db.Exec("INSERT INTO accounts(id,created,email,prefs) VALUES(?,unixepoch(),?,?)", id, id+"@example.org", pack(p)); e != nil {
			t.Fatal(e)
		}
	}
	token := token()
	cookie := &http.Cookie{Name: "gt_session", Value: token}
	if _, e := a.db.Exec("INSERT INTO sessions VALUES(?,'marked',?,?)", digest(token), now()+600, now()); e != nil {
		t.Fatal(e)
	}
	first := sampleBatch(at, "EXAMPLE1")
	d := saveBatch(t, a, at, first)
	if sqlCount(t, a, "code_jobs") != 5 {
		t.Fatal("expected opt-in only")
	}
	if _, e := a.db.Exec("INSERT INTO paused_notifications VALUES('pause'); UPDATE accounts SET prefs='{}' WHERE id='cancel'"); e != nil {
		t.Fatal(e)
	}
	mark := func(i int) {
		w := call(a, "PUT", "me/code-marks/"+d.Codes[i].ID, `{"done":true}`, "", cookie)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	mark(0)
	sent := map[string][]string{}
	a.mail = func(_ context.Context, _ smtpConfig, to string, msg mailMessage) error {
		body := msg.Text
		if !strings.Contains(body, "/?event="+d.ID) {
			t.Fatal("missing deep link")
		}
		sent[to] = append(sent[to], body)
		return nil
	}
	dispatch := func(sec int64) {
		all, e := targets(a.db)
		if e != nil {
			t.Fatal(e)
		}
		a.dispatchCodes(ctx, all, at+sec)
	}
	dispatch(45)
	if len(sent) > 0 {
		t.Fatal("sent before batch window")
	}
	dispatch(61)
	dispatch(62)
	if len(sent) != 2 || len(sent["first@example.org"]) != 1 || len(sent["each@example.org"]) != 1 {
		t.Fatal(sent)
	}
	second := sampleBatch(at+90, "EXAMPLE2")
	third := sampleBatch(at+108, "EXAMPLE3")
	d = saveBatch(t, a, at+90, second)
	d = saveBatch(t, a, at+108, third)
	mark(1)
	mark(2)
	dispatch(151)
	if len(sent) != 2 || len(sent["first@example.org"]) != 1 || len(sent["each@example.org"]) != 2 || !strings.Contains(sent["each@example.org"][1], "EXAMPLE2\nEXAMPLE3") {
		t.Fatal("bad batch merge", sent)
	}
	closeAt := time.Unix(at+3900, 0).In(cn).Format(time.RFC3339)
	d = saveBatch(t, a, at+170, codeObservation{Version: "7.3", codeSource: codeSource{Key: "post-end", At: at + 170, End: closeAt}})
	dispatch(302)
	dispatch(303)
	if len(sent) != 2 || len(sent["first@example.org"]) != 2 || len(sent["each@example.org"]) != 3 {
		t.Fatal("deadline, pause or marks", sent)
	}
	if w := call(a, "GET", "me", "", "", cookie); !strings.Contains(w.Body.String(), d.Codes[2].ID) {
		t.Fatal("mark missing")
	}
	if w := call(a, "GET", "code-drops/"+d.ID, "", ""); strings.Contains(w.Body.String(), "codeMarks") || w.Code != 200 {
		t.Fatal("mark exposure")
	}
	if w := call(a, "GET", "events/"+d.ID, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"kind":"code"`) {
		t.Fatal(w.Body.String())
	}
	if w := call(a, "POST", "me/calendars", "{}", "", cookie); w.Code != 200 {
		t.Fatal("calendar")
	}
	var me struct{ Calendar string }
	json.Unmarshal(call(a, "GET", "me", "", "", cookie).Body.Bytes(), &me)
	cal := httptest.NewRecorder()
	a.handler().ServeHTTP(cal, httptest.NewRequest("GET", me.Calendar, nil))
	if cal.Code != 200 || strings.Count(cal.Body.String(), "BEGIN:VEVENT") != 1 || strings.Contains(cal.Body.String(), "VALARM") {
		t.Fatal(cal.Body.String())
	}
}

func TestMiyoliveTrustAndPartialData(t *testing.T) {
	a := testApp(t)
	at := now()
	title := "原神7.3前瞻"
	post := map[string]any{"uid": "75276539", "game_id": 2, "post_id": "12", "subject": "7.3版本前瞻特别节目预告", "created_at": at, "content": "前瞻兑换码：NOTSAFE", "structured_content": `[{"insert":"节目将于12月4日（本周五）20:00播出"}]`}
	aid := "75276539"
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/apihub/api/home/new":
			return reply(200, `{"retcode":0,"data":{"carousels":{},"navigator":[{"app_path":"https://webstatic.mihoyo.com/bbs/event/live/index.html?act_id=ea1234567"}]}}`), nil
		case "/post/wapi/userPost":
			return reply(200, `{"retcode":0,"data":{"list":[{"post":`+pack(post)+`}]}}`), nil
		case "/event/miyolive/index":
			return reply(200, fmt.Sprintf(`{"retcode":0,"data":{"streamer":{"aid":"%s"},"live":{"title":"%s","start":"%s","code_ver":"abcdef"}}}`, aid, title, time.Unix(at-30, 0).In(cn).Format(time.DateTime))), nil
		case "/event/miyolive/refreshCode":
			if r.URL.Query().Get("version") != "abcdef" || r.Header.Get("x-rpc-act_id") != "ea1234567" {
				t.Fatal("missing live metadata")
			}
			return reply(200, fmt.Sprintf(`{"retcode":0,"data":{"code_list":[{"code":""},{"code":"中文测试口令","title":"<p>奖励</p>","to_get_time":"%d"},{"code":"UNRELEASED","to_get_time":%d}]}}`, at, at+200)), nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	})
	f := codeFetch{app: a, game: "ys", at: at}
	f.hoyo(context.Background(), hoyoChannels["ys"])
	if len(f.entries) != 2 || len(f.entries[0].Codes) != 0 || len(f.entries[1].Codes) != 1 || f.entries[1].Codes[0].Value != "中文测试口令" || f.entries[1].Codes[0].Reward != "奖励" {
		t.Fatal(f.entries)
	}
	aid = "other"
	f.entries = nil
	f.hoyo(context.Background(), hoyoChannels["ys"])
	if len(f.entries) != 1 {
		t.Fatal("accepted unofficial room")
	}
}
func TestKuroDuplicateCommentAndOfficialCheck(t *testing.T) {
	a := testApp(t)
	at := now()
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/forum/search/v2/post" {
			return reply(200, fmt.Sprintf(`{"code":200,"data":{"postList":[{"postId":"42","userId":"10012001","postTitle":"4.0版本<em>前瞻通讯</em> | 回顾影像","createTimestamp":"%d"}]}}`, at*1000)), nil
		}
		if r.FormValue("postId") != "42" {
			t.Fatal("wrong thread")
		}
		item := `{"userId":"10012001","isPublisher":1,"commentId":"125","commentContent":[{"content":"4.0版本前瞻通讯兑换码：【TESTONLY1】、【TESTONLY2】请查收","children":[{"content":"TESTONLY1"}]}]}`
		return reply(200, `{"code":200,"data":{"stickComments":[`+item+`],"hotComments":[`+item+`],"postCommentList":[{"commentId":22,"userId":11,"isPublisher":1,"commentContent":[{"content":"兑换码：FAKEKEY"}]}]}}`), nil
	})
	f := codeFetch{app: a, game: "ww", at: at}
	f.kuro(context.Background())
	if len(f.entries) != 1 || len(f.entries[0].Codes) != 2 || f.entries[0].Key != "comment-125" || f.entries[0].Codes[0].Released != 0 {
		t.Fatal(f.entries)
	}
}

func TestCodeImageVerificationAndCache(t *testing.T) {
	a := reviewFixture(t, nil, nil)
	at := time.Date(2026, 12, 30, 20, 0, 0, 0, cn).Unix()
	f := codeFetch{app: a, game: "ys", at: at}
	count := 0
	a.media.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "upload-bbs.miyoushe.com" {
			t.Fatal(req.URL.Host)
		}
		return reply(200, "\x89PNG\r\n\x1a\n"), nil
	})
	a.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		count++
		b, _ := io.ReadAll(req.Body)
		input := string(b)
		if !strings.Contains(input, "preview_codes") || !strings.Contains(input, "data:image/png;base64") {
			t.Fatal("schema or image missing")
		}
		if count%2 == 0 {
			if strings.Contains(input, "公告正文") || strings.Contains(input, "0O0Q99") {
				t.Fatal("verifier saw first reading")
			}
			return reviewReply(`{"codes":["零零口令","OO0Q99"],"deadline":"1月2日 00:00"}`), nil
		}
		return reviewReply(`{"codes":["零零口令","0O0Q99","MISSEDVALUE"],"deadline":"1月2日 00:00"}`), nil
	})
	for _, source := range []string{"check", "check", "changed"} {
		o := sampleBatch(at)
		f.enrich(context.Background(), &o, "公告正文，兑换码见图片"+source, []string{"https://not-trusted.invalid/img.jpg", "https://upload-bbs.miyoushe.com/upload/test.png"})
		if len(o.Codes) != 1 || o.Codes[0].Value != "零零口令" || o.End != "2027-01-02T00:00:00+08:00" {
			t.Fatal(o)
		}
	}
	if count != 4 {
		t.Fatal("expected 2 calls per changed document", count)
	}
	a.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		return reviewReply(`{"codes":["GUESSED","CODEABC"],"deadline":"1月2日 00:00"}`), nil
	})
	o := sampleBatch(at)
	f.enrich(context.Background(), &o, "兑换码：CODEABC123，版本将于1月2日 00:00开启", nil)
	if len(o.Codes) > 0 || o.End != "" {
		t.Fatal("AI invented a code or expiry", o)
	}
}

func TestCodePushAndOldImports(t *testing.T) {
	a := testApp(t)
	at := now()
	key, e := ecdh.P256().GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	device := pack(map[string]any{"endpoint": "https://push.example.org/local-test", "keys": map[string]string{"auth": base64.RawURLEncoding.EncodeToString(random(16)), "p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())}})
	p := Prefs{Games: map[string]Rule{"ys": {Types: []string{}, Codes: &codeRule{Mode: "each", Deadline: true}}}}
	if _, e = a.db.Exec("INSERT INTO accounts(id,created,prefs) VALUES('u',unixepoch(),?)", pack(p)); e != nil {
		t.Fatal(e)
	}
	if _, e = a.db.Exec("INSERT INTO devices(id,uid,body) VALUES('dev','u',?)", a.seal(device)); e != nil {
		t.Fatal(e)
	}
	all, e := targets(a.db)
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	a.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "push.example.org" || req.Header.Get("Content-Encoding") != "aes128gcm" {
			t.Fatal("push transport")
		}
		return reply(201, ""), nil
	})
	d := saveBatch(t, a, at, sampleBatch(at-daySeconds, "OLDVALUE"))
	if sqlCount(t, a, "code_jobs") != 0 {
		t.Fatal("historic backfill was queued")
	}
	first := sampleBatch(at, "FRESHVALUE")
	first.End = sourceDate(at + daySeconds)
	d = saveBatch(t, a, at, first)
	if d.Revision != 2 || !d.active(at) {
		t.Fatal(d)
	}
	for range 2 {
		a.dispatchCodes(context.Background(), all, at+60)
	}
	if calls != 1 {
		t.Fatal("date-only expiry or push dedup", calls)
	}
	last := sampleBatch(at+65, "WITHDRAWN")
	saveBatch(t, a, at+65, last)
	last.Withdrawn = true
	saveBatch(t, a, at+80, last)
	a.dispatchCodes(context.Background(), all, at+135)
	if calls != 1 {
		t.Fatal("withdrawn code sent")
	}
}

func TestCodeThrottleAndRetry(t *testing.T) {
	a := testApp(t)
	at := now()
	obs := sampleBatch(at, "KEEPME1")
	obs.Room = "show"
	before := saveBatch(t, a, at, obs)
	calls := 0
	a.media.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		r := reply(429, "")
		r.Header = http.Header{"Retry-After": {"960"}}
		return r, nil
	})
	if e := a.codeSync(context.Background(), "ys", true); e != nil {
		t.Fatal(e)
	}
	after, e := a.codeStatus("ys")
	if e != nil || calls != 1 || after.Failures != 1 || after.Next < at+960 {
		t.Fatal(e, calls, after)
	}
	if current := saveBatch(t, a, at); pack(before) != pack(current) {
		t.Fatal("failed upstream wiped codes")
	}
}

func TestCodeRoomPollAndCorrection(t *testing.T) {
	a := testApp(t)
	at := now()/300*300 + 60
	dt := time.Unix(at-300, 0).In(cn).Format(time.DateTime)
	obs := sampleBatch(at-300, "0O0OLD")
	obs.Room = "show"
	d := saveBatch(t, a, at, obs)
	count := 0
	a.media.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		count++
		switch req.URL.Path {
		case "/event/miyolive/index":
			return reply(200, fmt.Sprintf(`{"retcode":0,"data":{"streamer":{"aid":"75276539"},"live":{"title":"原神版本前瞻","start":"%s","code_ver":"second"}}}`, dt)), nil
		case "/event/miyolive/refreshCode":
			return reply(200, fmt.Sprintf(`{"retcode":0,"data":{"code_list":[{"code":"0O0OLD","to_get_time":%d},{"code":"BATCH2","to_get_time":%d}]}}`, at-50, at)), nil
		default:
			t.Fatal("extra request")
		}
		return nil, nil
	})
	f := codeFetch{app: a, game: "ys", at: at, drops: []codeDrop{d}}
	if !f.refreshRoom(context.Background(), hoyoChannels["ys"]) || count != 2 {
		t.Fatal("room not checked")
	}
	d = saveBatch(t, a, at, f.entries...)
	if len(d.Codes) != 2 || d.Codes[0].Released != at-50 || d.Revision != 2 {
		t.Fatal(d)
	}
	recap := sampleBatch(at+100, "0O0OLD")
	recap.Key = "post-another"
	d = saveBatch(t, a, at+100, recap)
	if d.Codes[0].Released != at-50 {
		t.Fatal("recap overwrote official release time")
	}
}

func TestCodeKuroCorrectionAndWithdrawal(t *testing.T) {
	a := testApp(t)
	at := now()
	f := sampleBatch(at, "OLDVALUE", "SECOND")
	f.Key = "comment-1"
	d := saveBatch(t, a, at, f)
	old := d.Codes[0].ID
	f.Codes[0].Value = "CORRECTED"
	d = saveBatch(t, a, at+60, f)
	if len(d.Codes) != 3 || !d.Codes[0].Revoked || d.Codes[0].ID != old || d.Codes[1].Revoked || d.Codes[2].Revoked {
		t.Fatal(d)
	}
	f.Codes = nil
	d = saveBatch(t, a, at+120, f)
	if !d.available(at + 120) {
		t.Fatal("blank comment withdrew codes")
	}
}

func TestCodeCalendarWithdrawalPreservesUID(t *testing.T) {
	a := testApp(t)
	at := now()
	o := sampleBatch(at, "CODE0123")
	o.Key = "post-9"
	o.End = time.Unix(at+7200, 0).In(cn).Format(time.RFC3339)
	before := saveBatch(t, a, at, o)
	p := Prefs{CalendarAlarms: true, DropRules: map[string]codeRule{before.ID: {Mode: "off", Deadline: true, Calendar: true}}}
	if !p.valid() {
		t.Fatal("single show subscription rejected")
	}
	ics := func(d codeDrop) string { return calendarBody(projectDrops(nil, []codeDrop{d}), p, a.origin) }
	if !strings.Contains(ics(before), "BEGIN:VALARM") {
		t.Fatal("missing initial alarm")
	}
	o.Codes = nil
	o.End = ""
	codeText(&o, "本次兑换码已作废")
	after := saveBatch(t, a, at+15, o)
	result := ics(after)
	if !strings.Contains(result, "STATUS:CANCELLED") || strings.Contains(result, "BEGIN:VALARM") || !strings.Contains(result, "UID:"+before.ID+"@") || !strings.Contains(result, "SEQUENCE:2") {
		t.Fatal(result)
	}
}

func TestZZZLiveSingleSlotReplay(t *testing.T) {
	a := testApp(t)
	at := now()
	start := time.Unix(at-1800, 0).In(cn)
	uid := hoyoChannels["zzz"].uid
	a.media.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/event/miyolive/index":
			return reply(200, fmt.Sprintf(`{"retcode":0,"data":{"streamer":{"aid":"%s"},"live":{"title":"绝区零 3.3 特别直播","start":"%s","code_ver":"v"}}}`, uid, start.Format(time.DateTime))), nil
		case "/event/miyolive/refreshCode":
			return reply(200, fmt.Sprintf(`{"retcode":0,"data":{"code_list":[{"code":"00ZZZTEST","to_get_time":%d}]}}`, at)), nil
		default:
			t.Fatal("unexpected upstream")
		}
		return nil, nil
	})
	f := codeFetch{app: a, game: "zzz", at: at}
	f.live(context.Background(), hoyoChannels["zzz"], "zzzdemo")
	if len(f.entries) != 1 || f.entries[0].Version != "3.3" || len(f.entries[0].Codes) != 1 {
		t.Fatal(f.entries)
	}
	preview := codeObservation{Version: "3.3", codeSource: codeSource{Key: "post-99", Start: start.Add(15 * time.Minute).Format(time.RFC3339), At: at - daySeconds}}
	if n, _, e := a.saveObservations("zzz", append(f.entries, preview), at); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	drops, e := loadDrops(a.db, "WHERE game='zzz'")
	if e != nil || len(drops) != 1 || drops[0].Start != preview.Start || drops[0].End != "" || len(projectDrops(nil, drops)) != 1 {
		t.Fatal(e, drops)
	}
}

func TestCodeAdminOnly(t *testing.T) {
	a := testApp(t)
	if w := call(a, "GET", "admin/code-drops?game=ww", "", ""); w.Code == 200 {
		t.Fatal("history without admin token")
	}
	if w := call(a, "PUT", "admin/games/ww/codes", `{"enabled":false}`, a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if s, e := a.codeStatus("ww"); e != nil || s.Enabled {
		t.Fatal(s, e)
	}
	if w := call(a, "POST", "admin/games/ww/codes/sync", "{}", a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := call(a, "POST", "admin/games/ww/codes/sync", "{}", a.admin); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w := call(a, "POST", "admin/games/ak/codes/sync", "{}", a.admin); w.Code != 404 {
		t.Fatal(w.Code)
	}
}
