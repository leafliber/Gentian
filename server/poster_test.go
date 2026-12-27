package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPosterRecheck(t *testing.T) {
	for _, tc := range []struct {
		name, secondTitle, secondTime string
		confirm                       bool
	}{
		{"consistent", "节日挑战", "10:00", true},
		{"time disagrees", "节日挑战", "18:00", false},
		{"title disagrees", "预约挑战", "10:00", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			cfg := defaults()
			cfg.Daily = 2
			cfg.key = "test-only"
			d := Document{Game: "ys", Title: "特别公告", Text: "初次提取的上下文", Images: []string{"https://sdk-webstatic.mihoyo.com/ann/test.png"}}
			a.media.Transport = roundTrip(func(r *http.Request) (*http.Response, error) { return reply(200, "\x89PNG\r\n\x1a\n"), nil })
			calls := 0
			a.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				raw, _ := io.ReadAll(r.Body)
				body := string(raw)
				if !strings.Contains(body, "data:image/png;base64,") {
					t.Fatal("missing image")
				}
				title, clock := "节日挑战", "10:00"
				if calls == 2 {
					if strings.Contains(body, d.Text) || strings.Contains(body, title) || strings.Contains(body, "2027/03/01") {
						t.Fatal("second read biased by first response or text")
					}
					title, clock = tc.secondTitle, tc.secondTime
				}
				at := "2027/03/01 " + clock
				result := pack(map[string]any{"events": []any{map[string]any{"kind": "event", "title": title, "start": at, "end": "", "summary": "", "evidence": "活动开启 " + at}}})
				return reply(200, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":`+pack(result)+`}]}]}`), nil
			})
			events, e := a.extract(context.Background(), cfg, d)
			if e != nil || len(events) != 1 || calls != 2 || a.reserve(2) {
				t.Fatalf("unexpected usage %v %d %v", e, calls, events)
			}
			ev := events[0]
			if ev.ImageVerified != tc.confirm || ev.Tentative == tc.confirm {
				t.Fatalf("wrong verification: %+v", ev)
			}
			ev.Game = "ys"
			p := Prefs{Games: map[string]Rule{"ys": {Types: []string{"event"}}}}
			if strings.Contains(calendarBody([]Event{ev}, p, ""), "BEGIN:VEVENT") != tc.confirm {
				t.Fatal("calendar published wrong schedule")
			}
		})
	}
}
