package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	planetHost = "act-api-takumi-static.mihoyo.com"
	planetList = "https://" + planetHost + "/content_v2_user/app/26702175a73c4f67/getContentList?iChanId=1262&iPage=1&iPageSize=24&sLangKey=zh-cn"
	rocoHost   = "apps.game.qq.com"
	rocoList   = "https://" + rocoHost + "/wmp/v3.1/?p0=467&p1=searchNewsKeywordsList&page=1&pagesize=24&order=sIdxTime&type=iTag&id=135110&source=web_pc"
	rocoDetail = "https://" + rocoHost + "/wmp/v3.1/public/searchNews.php?p0=467&source=web_pc&id="
)

var nonSchedule = regexp.MustCompile(`开奖公示|问题解答|违规|处罚公告|反外挂|外挂违规|周边运行|概率公示|社区友好|充值返还|防沉迷|运营声明|设备推荐|内容创作指引|泄密|旗舰店|问卷|玩法调研|售票|衍生品|使用说明|使用声明|公测PV|制作组通讯|已开售|常规修复|更新修复说明|护航指引|已知问题|常见问题|FAQ`)

func officialNotice(g Game, id, title, body, ref, cover string) Document {
	clean := plain(strings.ReplaceAll(title, `\n`, " "))
	d := Document{ID: g.ID + "-" + id, Game: g.ID, Title: clean, Text: plain(body), originalTitle: title, originalContent: body}
	if date := cut(ref, 10); len(date) == 10 {
		if _, err := time.Parse(time.DateOnly, date); err == nil {
			d.Reference = date
		}
	}
	if strings.HasPrefix(cover, "//") {
		cover = "https:" + cover
	}
	if allowedImage(cover) {
		d.Cover = cover
	}
	inlineImages(body, func(src string) {
		if strings.HasPrefix(src, "//") {
			src = "https:" + src
		}
		if allowedImage(src) && !slices.Contains(d.Images, src) {
			d.Images = append(d.Images, src)
		}
	})
	if d.Cover == "" && len(d.Images) > 0 {
		d.Cover = d.Images[0]
	}
	if d.Text == "" && len(d.Images) == 0 && d.Cover != "" {
		d.Images = []string{d.Cover}
	}
	return d
}
func checkedBatch(batch []Document) ([]Document, error) {
	seen := map[string]bool{}
	out := make([]Document, 0, len(batch))
	for _, d := range batch {
		if d.Title == "" || seen[d.ID] || nonSchedule.MatchString(d.Title) || d.Text == "" && len(d.Images) == 0 {
			continue
		}
		seen[d.ID] = true
		out = append(out, d)
	}
	if len(out) == 0 {
		return nil, errors.New("未获取可用公告，保留历史日程")
	}
	return out, nil
}

// Detail responses are re-read even when the index has the same publication
// timestamp. Keep a bounded number in flight and never prune on partial failure.
func collectDetails(ctx context.Context, ids []string, get func(context.Context, string) Document) []Document {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out := make([]Document, len(ids))
	var wg sync.WaitGroup
	jobs := make(chan int, len(ids))
	for i := range ids {
		jobs <- i
	}
	close(jobs)
	for range min(len(ids), 3) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				out[i] = get(ctx, ids[i])
			}
		})
	}
	wg.Wait()
	return out
}

func pullPlanet(ctx context.Context, c *http.Client, g Game) ([]Document, error) {
	b, err := fetch(ctx, c, planetList, 8<<20)
	if err != nil {
		return nil, err
	}
	var data struct {
		Retcode int
		Data    struct {
			List []struct {
				IInfoID                             int
				STitle, SContent, SExt, DtStartTime string
			}
		}
	}
	if json.Unmarshal(b, &data) != nil || data.Retcode != 0 {
		return nil, errors.New("星布谷地公告接口异常")
	}
	var docs []Document
	for _, item := range data.Data.List {
		if item.IInfoID <= 0 {
			continue
		}
		var ext struct{ Image []struct{ URL string } }
		var cover string
		if json.Unmarshal([]byte(item.SExt), &ext) == nil && len(ext.Image) > 0 {
			cover = ext.Image[0].URL
		}
		docs = append(docs, officialNotice(g, "n"+strconv.Itoa(item.IInfoID), item.STitle, item.SContent, item.DtStartTime, cover))
	}
	return checkedBatch(docs)
}

func numericID(s string) bool {
	id, err := strconv.ParseUint(s, 10, 64)
	return err == nil && id > 0
}

// The Tencent news service embeds its JSON detail in a JS assignment. Decode
// only that payload, without evaluating the upstream script or following links.
func rocoArticle(raw []byte, id string, g Game) Document {
	raw = bytes.TrimSpace(raw)
	if bytes.HasPrefix(raw, []byte("var searchObj=")) {
		raw = bytes.TrimSuffix(bytes.TrimSpace(raw[len("var searchObj="):]), []byte(";"))
	}
	var detail struct {
		Status int
		Msg    struct{ INewsID, STitle, SContent, SIdxTime, SIMG string }
	}
	if json.Unmarshal(raw, &detail) != nil || detail.Status != 0 || detail.Msg.INewsID != id {
		return Document{}
	}
	m := detail.Msg
	return officialNotice(g, "n"+id, m.STitle, m.SContent, m.SIdxTime, m.SIMG)
}
func pullRoco(ctx context.Context, c *http.Client, g Game) ([]Document, error) {
	raw, err := fetch(ctx, c, rocoList, 4<<20)
	if err != nil {
		return nil, err
	}
	var data struct {
		Status int
		Msg    struct {
			Result []struct{ INewsID, STitle, SRedirectURL string }
		}
	}
	if json.Unmarshal(raw, &data) != nil || data.Status != 0 {
		return nil, errors.New("洛克王国新闻目录异常")
	}
	var ids []string
	for _, item := range data.Msg.Result {
		if numericID(item.INewsID) && !nonSchedule.MatchString(item.STitle) && item.SRedirectURL == "" {
			ids = append(ids, item.INewsID)
		}
	}
	docs := collectDetails(ctx, ids, func(ctx context.Context, id string) Document {
		raw, err := fetch(ctx, c, rocoDetail+id, 4<<20)
		if err != nil {
			return Document{}
		}
		return rocoArticle(raw, id, g)
	})
	return checkedBatch(docs)
}
