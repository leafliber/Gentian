package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
)

const (
	akHost       = "ak-webview.hypergryph.com"
	akBulletin   = "https://" + akHost + "/api/game/bulletin"
	akNews       = "https://ak.hypergryph.com/news"
	endfieldHost = "game-hub.hypergryph.com"
	endfieldList = "https://" + endfieldHost + "/bulletin/v2/aggregate?type=0&code=endfield_5SD9TN&hideDetail=0"
)

func chinaDate(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).In(cn).Format(time.DateOnly)
}

func pullEndfield(ctx context.Context, c *http.Client, g Game) ([]Document, error) {
	b, err := fetch(ctx, c, endfieldList, 10<<20)
	if err != nil {
		return nil, err
	}
	var data struct {
		Code int
		Data struct {
			List []struct {
				CID, Title, Header string
				StartAt            int64
				Data               struct{ HTML, URL string }
			}
		}
	}
	if json.Unmarshal(b, &data) != nil || data.Code != 0 {
		return nil, errors.New("终末地公告接口异常")
	}
	var docs []Document
	for _, v := range data.Data.List {
		if !numericID(v.CID) {
			continue
		}
		title := v.Header
		if title == "" {
			title = v.Title
		}
		docs = append(docs, officialNotice(g, "n"+v.CID, title, v.Data.HTML, chinaDate(v.StartAt), v.Data.URL))
	}
	return checkedBatch(docs)
}

func pullArknights(ctx context.Context, c *http.Client, g Game) ([]Document, error) {
	raw, err := fetch(ctx, c, akBulletin+"List?target=IOS", 3<<20)
	if err != nil {
		return nil, err
	}
	var data struct {
		Code, Status int
		Data         struct {
			List []struct {
				CID, Title string
				Category   int
			}
		}
	}
	if json.Unmarshal(raw, &data) != nil || data.Code != 0 || data.Status != 0 || len(data.Data.List) == 0 {
		return nil, errors.New("明日方舟公告目录异常")
	}
	var ids []string
	for _, v := range data.Data.List {
		if (v.Category == 1 || v.Category == 4) && numericID(v.CID) && !nonSchedule.MatchString(v.Title) {
			ids = append(ids, v.CID)
		}
	}
	docs := collectDetails(ctx, ids, func(ctx context.Context, id string) Document {
		b, err := fetch(ctx, c, akBulletin+"/"+id, 4<<20)
		if err != nil {
			return Document{}
		}
		var res struct {
			Code, Status int
			Data         struct{ CID, Title, Header, Content, BannerImageURL, DisplayTime string }
		}
		if json.Unmarshal(b, &res) != nil || res.Code != 0 || res.Status != 0 || res.Data.CID != id {
			return Document{}
		}
		v := res.Data
		if v.Header != "" {
			v.Title = v.Header
		}
		return officialNotice(g, "n"+id, v.Title, v.Content, v.DisplayTime, v.BannerImageURL)
	})
	// The in-game carousel omits maintenance notices. Read just those from
	// the official website, without duplicating its copies of game events.
	if b, err := fetch(ctx, c, akNews, 3<<20); err == nil {
		docs = append(docs, akUpdates(ctx, c, g, b)...)
	}
	return checkedBatch(docs)
}

type akWebItem struct {
	CID, Title  string
	DisplayTime int64
}

func akUpdateIndex(page []byte) []akWebItem {
	// The server-rendered news list is JSON inside a quoted page fragment.
	// Read the JSON string, never execute page scripts.
	for _, part := range bytes.Split(page, []byte("self.__next_f.push([1,"))[1:] {
		var content string
		if !bytes.Contains(part, []byte("initialData")) || json.NewDecoder(bytes.NewReader(part)).Decode(&content) != nil {
			continue
		}
		_, data, ok := strings.Cut(content, `"initialData":`)
		if !ok {
			continue
		}
		var index struct{ Latest struct{ List []akWebItem } }
		if json.NewDecoder(strings.NewReader(data)).Decode(&index) == nil {
			return index.Latest.List
		}
	}
	return nil
}

func akUpdates(ctx context.Context, c *http.Client, g Game, page []byte) []Document {
	rows := map[string]akWebItem{}
	var ids []string
	for _, v := range akUpdateIndex(page) {
		if numericID(v.CID) && (strings.Contains(v.Title, "更新公告") || strings.Contains(v.Title, "维护公告") || strings.Contains(v.Title, "前瞻直播")) {
			ids = append(ids, v.CID)
			rows[v.CID] = v
		}
	}
	return collectDetails(ctx, ids, func(ctx context.Context, id string) Document {
		raw, err := fetch(ctx, c, akNews+"/"+id, 3<<20)
		if err != nil {
			return Document{}
		}
		page, err := xhtml.Parse(bytes.NewReader(raw))
		if err != nil {
			return Document{}
		}
		var body strings.Builder
		for n := range page.Descendants() {
			if n.Type == xhtml.ElementNode && n.Data == "p" {
				xhtml.Render(&body, n)
			}
		}
		r := rows[id]
		if !strings.Contains(body.String(), "更新") && !strings.Contains(body.String(), "维护") && !strings.Contains(body.String(), "前瞻") {
			return Document{}
		}
		return officialNotice(g, "w"+id, r.Title, body.String(), chinaDate(r.DisplayTime), "")
	})
}
