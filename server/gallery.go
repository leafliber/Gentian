package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"slices"
	"strings"
)

// Tencent publishes patch notes as galleries of long posters. Keep the original
// for display and history. Only model inputs are cut, with overlapping text lines.
func posterParts(raw []byte, mime string) ([][]byte, string, error) {
	return splitPoster(raw, mime, 1830, 130, true)
}
func splitPoster(raw []byte, mime string, height, overlap int, onlyLong bool) ([][]byte, string, error) {
	if mime == "image/webp" {
		return [][]byte{raw}, mime, nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 24_000_000/cfg.Height || cfg.Height > 32000 {
		return nil, "", errors.New("海报格式或尺寸异常")
	}
	if cfg.Height <= height || onlyLong && cfg.Height < 3*cfg.Width {
		return [][]byte{raw}, mime, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", errors.New("海报读取失败")
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, "", errors.New("海报无法分段")
	}
	var parts [][]byte
	for top := 0; top < cfg.Height; top += height - overlap {
		var buf bytes.Buffer
		bottom := min(top+height, cfg.Height)
		if err := jpeg.Encode(&buf, sub.SubImage(image.Rect(0, top, cfg.Width, bottom)), &jpeg.Options{Quality: 92}); err != nil {
			return nil, "", err
		}
		parts = append(parts, buf.Bytes())
		if bottom == cfg.Height {
			break
		}
	}
	return parts, "image/jpeg", nil
}

func (d Document) posterLimit() int {
	if d.Game == "roco" {
		return 16
	}
	return 6
}

var errReread = errors.New("海报复核结果不一致")

func unconfirmed(events []Event) bool {
	return slices.ContainsFunc(events, func(e Event) bool { return e.Tentative && exactTime(e) })
}

func (d Document) calendarPoster() bool {
	return d.Game == "endfield" && d.Text == "" && strings.Contains(d.Title, "版本日历") && len(d.Images) == 1 && allowedImage(d.Images[0])
}

func (a *App) extractCalendar(ctx context.Context, c Config, d Document, trace *parseTrace) ([]Event, error) {
	var used int
	a.db.QueryRow("SELECT calls FROM usage WHERE day=?", usageDate()).Scan(&used)
	if used >= c.Daily {
		return nil, errBudget
	}
	raw, e := fetch(ctx, a.media, d.Images[0], 6<<20)
	if e != nil {
		return nil, e
	}
	mime := http.DetectContentType(raw)
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		return nil, errors.New("版本日历图片格式异常")
	}
	parts, mime, e := splitPoster(raw, mime, 960, 220, false)
	if e != nil {
		return nil, e
	}
	trace.Sections = true
	return a.extractGallery(ctx, c, d, trace, len(parts), func(i int) ([]Event, error) {
		// Preserve the publication year, withholding text and dates inferred
		// from the rest of the article. These date-only readings stay tentative.
		return a.requestEvents(ctx, c, Document{Game: d.Game, Reference: d.Reference}, []map[string]string{imageData(mime, parts[i])}, calendarPrompt, trace)
	})
}

func (a *App) extractGallery(ctx context.Context, c Config, d Document, trace *parseTrace, count int, extract func(int) ([]Event, error)) ([]Event, error) {
	var events []Event
	var issue error
	key := digest(pack(d) + ":" + pack(c.Revision))
	for i := range count {
		if i >= 16 {
			return events, errors.New("公告图片超出本次处理上限")
		}
		if ctx.Err() != nil {
			return events, ctx.Err()
		}
		var raw string
		var page []Event
		n := i + 1
		// A retry for one ambiguous page should not bill every other page again.
		if a.db.QueryRow("SELECT events FROM poster_pages WHERE doc=? AND page=? AND cache_key=?", d.ID, n, key).Scan(&raw) == nil && json.Unmarshal([]byte(raw), &page) == nil {
			trace.CachedPages = append(trace.CachedPages, n)
		} else {
			offset := len(trace.Reads)
			var err error
			page, err = extract(i)
			for _, read := range trace.Reads[offset:] {
				read.Page = n
			}
			if err == nil && len(trace.Reads)-offset > 1 && unconfirmed(page) {
				err = errReread
			}
			if err == nil {
				a.db.Exec("INSERT OR REPLACE INTO poster_pages(doc,page,cache_key,events) VALUES(?,?,?,?)", d.ID, n, key, pack(page))
			} else if errors.Is(err, errBudget) || errors.Is(err, errService) {
				return append(events, page...), err
			} else {
				issue = err
			}
		}
		for _, ev := range page {
			events = appendUnique(events, ev)
		}
	}
	return events, issue
}
