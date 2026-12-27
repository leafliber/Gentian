package main

import (
	"context"
	"net/http"
	"os"
	"testing"
)

func TestKuroAdapter(t *testing.T) {
	raw := `{"game":[{"id":"1","tabTitle":"4.0版本内容说明","content":"更新维护时间：2026年12月22日04:00 ~ 2026年12月22日11:00（UTC+8）","startTimeMs":1797901200000},{"id":"2","tabTitle":"非公开","content":"限定","whiteList":["test"]}],
        "activity":[{"id":"1","tabTitle":"重复","content":"重复"}],
        "recommend":[{"id":"3","tabTitle":"角色活动唤取","content":"<p>活动时间 4.0版本更新后 ~ 2027年1月14日09:59</p>","tabBanner":"https://aki-gm-resources-back.aki-game.com/notice/image/test.jpg"}]}`
	g := findGame("ww")
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != kuroHost {
			t.Fatal(r.URL.Host)
		}
		return reply(200, raw), nil
	})}
	docs, err := g.collect(context.Background(), client, g)
	if err != nil || len(docs) != 2 || docs[1].Cover == "" || docs[0].Reference != "2026-12-22" {
		t.Fatal(err, docs)
	}
	a := testApp(t)
	if ev := runNotice(t, a, docs[0]); ev.Kind != "version" || ev.Start != "2026-12-22T04:00:00+08:00" || ev.End != "" {
		t.Fatal(ev)
	}
	if ev := runNotice(t, a, docs[1]); ev.Kind != "banner" || ev.Start != "" || ev.End != "2027-01-14T09:59:00+08:00" {
		t.Fatal(ev)
	}
	raw = "{}"
	if _, err = g.collect(context.Background(), client, g); err == nil {
		t.Fatal("empty snapshot accepted")
	}
}
func TestKuroSample(t *testing.T) {
	path := os.Getenv("GENTIAN_KURO_SAMPLE")
	if path == "" {
		t.Skip("set GENTIAN_KURO_SAMPLE to replay the public game notice response")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g := findGame("ww")
	docs, err := g.collect(context.Background(), &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, string(b)), nil })}, g)
	if err != nil {
		t.Fatal(err)
	}
	a := testApp(t)
	if err = a.ingest(g, docs); err != nil {
		t.Fatal(err)
	}
	for range docs {
		if ok, e := a.process(context.Background()); e != nil || !ok {
			t.Fatal(e)
		}
	}
	events, e := a.allEvents()
	if e != nil || len(events) == 0 {
		t.Fatal(e)
	}
	t.Log(len(docs), "notices,", len(events), "events")
	for _, ev := range events {
		t.Log(ev.ID, ev.Kind, ev.Title, ev.Start, ev.End)
	}
}
