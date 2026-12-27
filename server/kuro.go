package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"
)

const kuroHost = "aki-gm-resources-back.aki-game.com"
const kuroNotices = "https://" + kuroHost + "/gamenotice/G152/76402e5b20be2c39f095a152090afddc/zh-Hans.json"

type kuroNotice struct {
	ID                           string
	TabTitle, Content, TabBanner string
	WhiteList                    []json.RawMessage
	StartTimeMs                  int64
}

func pullKuro(ctx context.Context, client *http.Client, g Game) ([]Document, error) {
	raw, err := fetch(ctx, client, kuroNotices, 12<<20)
	if err != nil {
		return nil, err
	}
	var data struct{ Game, Activity, Recommend []kuroNotice }
	if json.Unmarshal(raw, &data) != nil {
		return nil, errors.New("鸣潮公告格式异常")
	}
	var batch []Document
	seen := map[string]bool{}
	for _, set := range [][]kuroNotice{data.Game, data.Activity, data.Recommend} {
		for _, row := range set {
			id, err := strconv.ParseUint(row.ID, 10, 64)
			if err != nil || id == 0 || len(row.WhiteList) > 0 || seen[row.ID] {
				continue
			}
			d := Document{ID: g.ID + "-n" + row.ID, Game: g.ID, Title: plain(row.TabTitle), Text: plain(row.Content),
				originalTitle: row.TabTitle, originalContent: row.Content}
			// The client display window is not the activity period.
			if row.StartTimeMs > 0 {
				d.Reference = time.UnixMilli(row.StartTimeMs).In(cn).Format(time.DateOnly)
			}
			if allowedImage(row.TabBanner) {
				d.Cover = row.TabBanner
			}
			inlineImages(row.Content, func(src string) {
				if allowedImage(src) && !slices.Contains(d.Images, src) {
					d.Images = append(d.Images, src)
				}
			})
			if d.Text == "" && len(d.Images) == 0 && d.Cover != "" {
				d.Images = []string{d.Cover}
			}
			if d.Title == "" || d.Text == "" && len(d.Images) == 0 {
				continue
			}
			seen[row.ID] = true
			batch = append(batch, d)
		}
	}
	if len(batch) == 0 {
		return nil, errors.New("鸣潮公告为空，保留上次结果")
	}
	return batch, nil
}
