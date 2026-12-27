package main

import (
	"context"
	"log"
	"net/http"
	"time"
)

// Some publishers replace a poster in place. Rotate through the model's
// permitted inputs using HEAD, without downloading a gallery on every poll.
// A changed validator needs two observations to avoid CDN oscillation.
func (a *App) checkPosters(ctx context.Context, docs []Document) {
	urls := []string{}
	for _, d := range docs {
		for _, src := range d.Images[:min(d.posterLimit(), len(d.Images))] {
			if allowedImage(src) {
				urls = append(urls, src)
			}
		}
	}
	if len(urls) == 0 {
		return
	}
	rows, err := a.db.Query(`SELECT DISTINCT i.value FROM json_each(?) i LEFT JOIN poster_checks p ON p.url=i.value
        WHERE p.checked IS NULL OR p.checked<? OR p.candidate<>'' ORDER BY p.checked,i.value LIMIT 8`, pack(urls), now()-3600)
	if err != nil {
		log.Print("poster checks unavailable")
		return
	}
	var due []string
	for rows.Next() {
		var src string
		if rows.Scan(&src) == nil {
			due = append(due, src)
		}
	}
	rows.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, src := range due {
		if ctx.Err() != nil {
			return
		}
		stamp := a.posterStamp(ctx, src)
		_, err = a.db.Exec(`INSERT INTO poster_checks(url,checked,stamp) VALUES(?,?,?)
            ON CONFLICT(url) DO UPDATE SET checked=excluded.checked,
            changes=changes+(candidate<>'' AND candidate=excluded.stamp),
            stamp=CASE WHEN excluded.stamp<>'' AND (stamp='' OR candidate=excluded.stamp) THEN excluded.stamp ELSE stamp END,
            candidate=CASE WHEN excluded.stamp='' THEN candidate
              WHEN stamp='' OR stamp=excluded.stamp OR candidate=excluded.stamp THEN ''
              ELSE excluded.stamp END`, src, now(), stamp)
		if err != nil {
			log.Print("poster check could not be saved")
			return
		}
	}
}
func (a *App) posterStamp(ctx context.Context, src string) string {
	req, e := http.NewRequestWithContext(ctx, http.MethodHead, src, nil)
	if e != nil {
		return ""
	}
	resp, e := a.media.Do(req)
	if e != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	if tag := resp.Header.Get("ETag"); tag != "" {
		return digest(tag)
	}
	if date := resp.Header.Get("Last-Modified"); date != "" {
		return digest(date)
	}
	return ""
}
