package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func sampleArt(t *testing.T, w, h int, red uint8) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+3] = red, 255
	}
	img.Set(0, 0, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func publicArt(t *testing.T, a *App, id string) artPair {
	t.Helper()
	w := call(a, "GET", "games", "", "")
	var result []struct {
		ID  string
		Art artPair
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || strings.Contains(w.Body.String(), "provider") {
		t.Fatalf("invalid public registry: %s", w.Body)
	}
	for _, g := range result {
		if g.ID == id {
			return g.Art
		}
	}
	t.Fatalf("%s missing", id)
	return artPair{}
}

func TestArtUploadAndCache(t *testing.T) {
	a := testApp(t)
	const endpoint = "admin/games/ys/art/"
	for _, op := range []struct{ method, slot string }{{"PUT", "icon"}, {"DELETE", "cover"}, {"POST", "refresh"}} {
		if got := call(a, op.method, endpoint+op.slot, "", ""); got.Code != 401 {
			t.Fatalf("%s without token: %d", op.method, got.Code)
		}
	}
	for _, v := range []struct {
		slot, body string
		want       int
	}{
		{"other", "", 404}, {"icon", "<svg/>", 400}, {"cover", strings.Repeat("x", uploadLimit+1), 413},
		{"icon", sampleArt(t, 12001, 1, 0), 400}, {"cover", sampleArt(t, 512, 256, 1)[:45], 400},
	} {
		if got := call(a, "PUT", endpoint+v.slot, v.body, a.admin); got.Code != v.want {
			t.Errorf("expected %d got %d: %s", v.want, got.Code, got.Body)
		}
	}
	original := sampleArt(t, 780, 520, 101)
	if got := call(a, "PUT", endpoint+"icon", original+"metadata", a.admin); got.Code != 200 {
		t.Fatal(got.Body)
	}
	icon := publicArt(t, a, "ys").Icon
	if !icon.Custom || icon.Width != 384 || icon.Height != 256 || !strings.HasPrefix(icon.URL, "/api/v1/games/ys/art/icon?v=") {
		t.Fatal(icon)
	}
	path := strings.TrimPrefix(icon.URL, "/api/v1/")
	res := call(a, "GET", path, "", "")
	tag := res.Header().Get("ETag")
	if res.Code != 200 || tag == "" || !strings.Contains(res.Header().Get("Cache-Control"), "immutable") || res.Header().Get("Content-Type") != "image/png" || bytes.Contains(res.Body.Bytes(), []byte("metadata")) {
		t.Fatal(res.Header())
	}
	request := httptest.NewRequest("GET", icon.URL, nil)
	request.Header.Set("If-None-Match", tag)
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, request)
	if w.Code != 304 || w.Body.Len() != 0 {
		t.Fatal(w.Code)
	}
	if got := call(a, "PUT", endpoint+"icon", sampleArt(t, 72, 72, 234), a.admin); got.Code != 200 {
		t.Fatal(got.Body)
	}
	old := call(a, "GET", path, "", "")
	if old.Header().Get("Cache-Control") != "no-store" || old.Header().Get("ETag") == tag {
		t.Fatal("outdated fingerprint retained")
	}
	if got := call(a, "DELETE", endpoint+"icon", "", a.admin); got.Code != 200 || publicArt(t, a, "ys").Icon.URL != "" {
		t.Fatal("no bundled fallback")
	}
}

func TestAutomaticArtworkAndOverrides(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	icon := sampleArt(t, 64, 64, 48)
	cover := sampleArt(t, 640, 360, 60)
	lookups := 0
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host + r.URL.Path {
		case "itunes.apple.com/lookup":
			lookups++
			if r.URL.Query().Get("id") != "1454663939" || r.URL.Query().Get("country") != "cn" {
				t.Fatal(r.URL)
			}
			return reply(200, `{"results":[{"trackId":1454663939,"version":"2.1.1","artworkUrl512":"https://is1-ssl.mzstatic.com/image/icon","screenshotUrls":["https://invalid.example/picture","https://is1-ssl.mzstatic.com/image/thumb/id/100x100.jpg"]}]}`), nil
		case "is1-ssl.mzstatic.com/image/icon":
			return reply(200, icon), nil
		case "is1-ssl.mzstatic.com/image/thumb/id/1440x810bb.jpg":
			return reply(200, cover), nil
		}
		t.Fatal(r.URL)
		return nil, nil
	})
	sync := func(want int) {
		t.Helper()
		if err := a.updateArt(ctx, "ak", &artBatch{}, false); err != nil || lookups != want {
			t.Fatalf("want %d store checks, got %d, err %v", want, lookups, err)
		}
	}
	sync(1)
	before := publicArt(t, a, "ak")
	if before.Icon.Width != 64 || before.Cover.Height != 360 || before.Cover.Custom {
		t.Fatal(before)
	}
	sync(1)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := a.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.ingest(findGame("ak"), []Document{{Game: "ak", ID: "ak-1", Title: "维护公告", Text: "版本更新"}}); err != nil {
		t.Fatal(err)
	}
	start := time.Now().In(cn).Add(24 * time.Hour)
	v := Event{ID: "e1", Doc: "ak-1", Game: "ak", Kind: "version", Start: start.Format(time.RFC3339), Tentative: true}
	exec("INSERT INTO events(id,doc,body,sequence,updated) VALUES('e1','ak-1',?,0,unixepoch())", pack(v))
	sync(1)
	// Cross-checking only promotes the public entry. The original stays tentative.
	exec("UPDATE docs SET state='ai' WHERE id='ak-1'")
	exec(`INSERT INTO schedule_reviews SELECT 'e1',0,hash,id,hash,'verified',unixepoch(),? FROM docs WHERE id='ak-1'`, pack(review{Check: Check{Doc: "ak-1", Method: "海报复核"}}))
	sync(2)
	events, err := a.allEvents()
	if err != nil {
		t.Fatal(err)
	}
	old := artSignal(events, "ak", start.Unix()-1)
	at := artSignal(events, "ak", start.Unix())
	if old == at {
		t.Fatal("release boundary ignored")
	}
	sync(2)
	v.Tentative = false
	v.Start = start.Add(2 * time.Hour).Format(time.RFC3339)
	exec("UPDATE events SET sequence=sequence+1, body=?", pack(v))
	sync(3)
	exec("INSERT INTO paused_games VALUES('ak')")
	exec("UPDATE art_sync SET retry=0")
	sync(3)
	const endpoint = "admin/games/ak/art/"
	if got := call(a, "PUT", endpoint+"icon", sampleArt(t, 92, 92, 45), a.admin); got.Code != 200 {
		t.Fatal(got.Body)
	}
	custom := publicArt(t, a, "ak").Icon
	icon = sampleArt(t, 96, 96, 83)
	cover = sampleArt(t, 720, 405, 100)
	if got := call(a, "POST", endpoint+"refresh", "", a.admin); got.Code != 200 || lookups != 4 {
		t.Fatal(got.Body)
	}
	updated := publicArt(t, a, "ak")
	if !custom.Custom || updated.Icon != custom || updated.Cover == before.Cover || updated.Cover.Width != 720 {
		t.Fatal(updated)
	}
	if got := call(a, "DELETE", endpoint+"icon", "", a.admin); got.Code != 200 {
		t.Fatal(got.Body)
	}
	restored := publicArt(t, a, "ak")
	if restored.Icon.Custom || restored.Icon.Width != 96 || restored.Cover != updated.Cover {
		t.Fatal(restored)
	}
	exec("DELETE FROM paused_games WHERE game='ak'")
	cover = "not an image"
	if got := call(a, "POST", endpoint+"refresh", "", a.admin); got.Code != 502 {
		t.Fatal("invalid cover accepted")
	}
	if publicArt(t, a, "ak") != restored {
		t.Fatal("last good official artwork lost")
	}
	meta, err := a.artStatus()
	if err != nil || meta["ak"].Error == "" || meta["ak"].Release != "2.1.1" || meta["ak"].Success == 0 {
		t.Fatalf("invalid failure status %v %v", meta, err)
	}
	sync(5)
	exec("UPDATE art_sync SET retry=0")
	cover = sampleArt(t, 800, 450, 52)
	sync(6)
	if publicArt(t, a, "ak").Cover.Width != 800 {
		t.Fatal("periodic refresh did not recover")
	}
}

func TestLauncherArtDirectory(t *testing.T) {
	for _, raw := range []string{"http://launcher-webstatic.mihoyo.com/a", "https://launcher-webstatic.mihoyo.com.example/a", "https://user@launcher-webstatic.mihoyo.com/a", "https://launcher-webstatic.mihoyo.com:443/a", "https://example.com/", "https://othermzstatic.com/image/a", "https://a.mzstatic.com/other"} {
		if artURL("ys", raw) || artURL("ak", raw) {
			t.Fatal("unexpected remote host", raw)
		}
	}
	for _, g := range games {
		if (launcherGames[g.ID] == "") == (storeApps[g.ID] == 0) {
			t.Fatalf("need exactly one source for %s", g.ID)
		}
	}
	calls := 0
	c := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != launcherURL {
			t.Fatal(r.URL)
		}
		return reply(200, `{"data":{"games":[{"biz":"hyg_cn","display":{"thumbnail":{"url":"fallback"}}},{"biz":"hk4e_cn","display":{"icon":{"url":"https://launcher-webstatic.mihoyo.com/a"},"background":{"url":"full"}}}]}}`), nil
	})}
	l := &launcherCatalog{}
	v, err := lookupArt(context.Background(), c, "ys", l)
	if err != nil || !artURL("ys", v.icon) || v.cover != "full" {
		t.Fatal(v, err)
	}
	v, err = lookupArt(context.Background(), c, "planet", l)
	if err != nil || calls != 1 || v.cover != "fallback" {
		t.Fatal(calls, v, err)
	}
}
