package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func outfitPoster() Document {
	return Document{ID: "ak-n9117", Game: "ak", Title: "忒斯特收藏 Part.2", Reference: "2026-12-23", Images: []string{"https://web.hycdn.cn/announce/images/test.jpg"}}
}

func mockOutfitReads(t *testing.T, a *App, titles ...string) {
	t.Helper()
	a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return reply(200, "\x89PNG\r\n\x1a\n"), nil
	})
	a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if len(titles) == 0 {
			t.Fatal("unexpected read")
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "忒斯特收藏") || !strings.Contains(string(body), "data:image/png;base64,") {
			t.Fatal("missing undated series name or poster")
		}
		if len(titles) == 1 && (strings.Contains(string(body), "Part.2") || strings.Contains(string(body), "12/23") || strings.Contains(string(body), "03:59") || strings.Contains(string(body), "忒斯特收藏」系列限时复刻")) {
			t.Fatal("second read included the announcement or first answer")
		}
		events := []suggestion{}
		if titles[0] != "" {
			events = append(events, suggestion{Kind: "event", Title: titles[0], Start: "12/23 20:30", End: "01/20 03:59", Evidence: "12/23 20:30 01/20 03:59"})
		}
		titles = titles[1:]
		return reviewReply(pack(map[string]any{"events": events})), nil
	})
}

func TestOutfitPoster(t *testing.T) {
	const rerun = "「忒斯特收藏」系列限时复刻"
	for _, tt := range []struct {
		name, first, second string
		confirmed           bool
	}{
		{"same rerun", rerun, "【忒斯特收藏】系列，限时复刻上架", true},
		{"new release differs", rerun, "「忒斯特收藏」系列新装限时上架", false},
		{"missed once", "", rerun, false},
		{"empty verification", rerun, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := testApp(t)
			mockOutfitReads(t, a, tt.first, tt.second)
			var trace parseTrace
			events, err := a.extractWithTrace(context.Background(), defaults(), outfitPoster(), &trace)
			if err != nil || len(events) != 1 || len(trace.Reads) != 2 || !trace.Reads[1].Verification {
				t.Fatalf("result %v, error %v, trace %s", events, err, pack(trace))
			}
			ev := events[0]
			if ev.Start != "2026-12-23T20:30:00+08:00" || ev.End != "2027-01-20T03:59:00+08:00" || ev.ImageVerified != tt.confirmed || ev.Tentative == tt.confirmed {
				t.Fatalf("incorrect time or status %+v", ev)
			}
		})
	}
}

func TestEmptyReparseKeepsPreviousCandidateSeparate(t *testing.T) {
	d := outfitPoster()
	prior := Event{ID: d.ID + "-prior", Doc: d.ID, Game: d.Game, Method: "ai", Kind: "event", Title: "「忒斯特收藏」系列限时复刻", Start: "2026-12-23T20:30:00+08:00", End: "2027-01-20T03:59:00+08:00", Tentative: true}
	a := reviewFixture(t, []Document{d}, []Event{prior})
	mockOutfitReads(t, a, "", "")
	path := "admin/docs/" + d.ID
	if w := call(a, "POST", path+"/reparse", "{}", a.admin); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if ok, err := a.process(context.Background()); err != nil || !ok {
		t.Fatalf("process %v %v", ok, err)
	}
	var res struct {
		Info docSummary
		Logs []historyItem
	}
	w := call(a, "GET", path, "", a.admin)
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || len(res.Logs) == 0 || res.Info.State != "skipped" || !strings.Contains(res.Info.Note, "沿用此前 1 项") || res.Logs[0].Note != res.Info.Note {
		t.Fatalf("bad reparse history %v %s", err, w.Body.String())
	}
	var tr parseTrace
	if err := json.Unmarshal(res.Logs[0].Trace, &tr); err != nil || len(tr.Reads) != 2 || len(tr.Retained) != 1 || tr.Retained[0] != prior.ID || len(tr.Results) != 1 || tr.Results[0].ID != prior.ID || !tr.Results[0].Tentative || tr.Results[0].Sequence != 0 {
		t.Fatalf("bad retained result %v %s", err, res.Logs[0].Trace)
	}
	for _, read := range tr.Reads {
		if read.Candidates == nil || len(read.Candidates) != 0 {
			t.Fatalf("expected empty list: %+v", read)
		}
	}
}
