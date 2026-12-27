package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	xhtml "golang.org/x/net/html"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Game struct {
	ID                       string `json:"id"`
	Name                     string `json:"name"`
	Studio                   string `json:"studio"`
	Region                   string `json:"region"`
	biz, host, server, level string
	collect                  sourceAdapter
}

type sourceAdapter func(context.Context, *http.Client, Game) ([]Document, error)

var games = []Game{
	{"ys", "原神", "米哈游", "国服", "hk4e", "hk4e-ann-api.mihoyo.com", "cn_gf01", "60", pullHoYo},
	{"sr", "崩坏：星穹铁道", "米哈游", "国服", "hkrpg", "hkrpg-ann-api.mihoyo.com", "prod_gf_cn", "70", pullHoYo},
	{"zzz", "绝区零", "米哈游", "国服", "nap", "announcement-api.mihoyo.com", "prod_gf_cn", "60", pullHoYo},
	{ID: "planet", Name: "星布谷地", Studio: "米哈游", Region: "国服", host: planetHost, collect: pullPlanet},
	{ID: "ww", Name: "鸣潮", Studio: "库洛游戏", Region: "国服", host: kuroHost, collect: pullKuro},
	{ID: "roco", Name: "洛克王国：世界", Studio: "腾讯游戏", Region: "国服", host: rocoHost, collect: pullRoco},
	{ID: "ak", Name: "明日方舟", Studio: "鹰角网络", Region: "国服", host: akHost, collect: pullArknights},
	{ID: "endfield", Name: "明日方舟：终末地", Studio: "鹰角网络", Region: "国服", host: endfieldHost, collect: pullEndfield},
}

func findGame(id string) Game {
	for _, g := range games {
		if g.ID == id {
			return g
		}
	}
	return Game{}
}
func (g Game) endpoint(action string) string {
	biz := g.biz + "_cn"
	q := url.Values{"game": {g.biz}, "game_biz": {biz}, "bundle_id": {biz}, "channel_id": {"1"}, "lang": {"zh-cn"}, "platform": {"pc"}, "region": {g.server}, "uid": {"100000000"}, "level": {g.level}}
	return "https://" + g.host + "/common/" + biz + "/announcement/api/" + action + "?" + q.Encode()
}

type announcement struct {
	ID                          int `json:"ann_id"`
	Title, Content, Banner, Img string
	Start                       string                 `json:"start_time"`
	Images                      []struct{ Img string } `json:"pic_list"`
}
type group struct {
	List  []announcement
	Types []group `json:"type_list"`
}
type envelope[T any] struct {
	Code int `json:"retcode"`
	Data struct {
		List     []T
		Pictures []T `json:"pic_list"`
	}
}
type Document struct {
	ID, Game, Title, Text, Cover, Reference string
	Images                                  []string
	ImageRevision                           int `json:",omitempty"`
	// Keep the exact source for inspection without changing the parser input hash.
	originalTitle, originalContent string
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
func plain(s string) string {
	// Timestamps in several clients are escaped <t class="t_gl"> fragments.
	z := xhtml.NewTokenizer(strings.NewReader(html.UnescapeString(s)))
	var b strings.Builder
	for {
		typ := z.Next()
		if typ == xhtml.ErrorToken {
			break
		}
		if typ == xhtml.TextToken {
			b.Write(z.Text())
			continue
		}
		name, _ := z.TagName()
		switch string(name) {
		case "p", "tr", "td", "br", "div", "li":
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(html.UnescapeString(b.String())), " ")
}
func inlineImages(content string, add func(string)) {
	z := xhtml.NewTokenizer(strings.NewReader(content))
	for typ := z.Next(); typ != xhtml.ErrorToken; typ = z.Next() {
		if typ != xhtml.StartTagToken && typ != xhtml.SelfClosingTagToken {
			continue
		}
		t := z.Token()
		if t.Data != "img" {
			continue
		}
		for _, a := range t.Attr {
			if a.Key == "src" {
				add(a.Val)
			}
		}
	}
}
func allowedImage(src string) bool {
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || strings.Contains(u.Path, "..") {
		return false
	}
	switch u.Hostname() {
	case kuroHost:
		return strings.HasPrefix(u.Path, "/notice/image/")
	case "static.gametalk.qq.com":
		return strings.HasPrefix(u.Path, "/image/467/")
	case "web.hycdn.cn":
		return strings.HasPrefix(u.Path, "/announce/images/") || strings.HasPrefix(u.Path, "/upload/image/")
	}
	return strings.HasSuffix(u.Hostname(), ".mihoyo.com") || strings.HasSuffix(u.Hostname(), ".hoyoverse.com")
}
func decodeSource(g Game, list, content []byte) ([]Document, error) {
	var meta envelope[group]
	var body envelope[announcement]
	if json.Unmarshal(list, &meta) != nil || json.Unmarshal(content, &body) != nil || meta.Code != 0 || body.Code != 0 {
		return nil, errors.New("公告接口返回异常")
	}
	refs := map[string]string{}
	var collect func([]group, string)
	collect = func(groups []group, section string) {
		for _, x := range groups {
			for _, row := range x.List {
				refs[section+strconv.Itoa(row.ID)] = cut(row.Start, 10)
			}
			collect(x.Types, section)
		}
	}
	collect(meta.Data.List, "n")
	collect(meta.Data.Pictures, "p")
	var result []Document
	for _, set := range []struct {
		section string
		rows    []announcement
	}{{"n", body.Data.List}, {"p", body.Data.Pictures}} {
		for _, row := range set.rows {
			if row.ID <= 0 {
				continue
			}
			k := set.section + strconv.Itoa(row.ID)
			d := Document{ID: g.ID + "-" + k, Game: g.ID, Title: plain(row.Title), Text: plain(row.Content), Reference: refs[k]}
			d.originalTitle, d.originalContent = row.Title, row.Content
			add := func(img string) {
				if !allowedImage(img) {
					return
				}
				if d.Cover == "" {
					d.Cover = img
				}
				if !slices.Contains(d.Images, img) {
					d.Images = append(d.Images, img)
				}
			}
			add(row.Img)
			for _, p := range row.Images {
				add(p.Img)
			}
			if allowedImage(row.Banner) {
				d.Cover = row.Banner
			}
			if d.Text == "" {
				add(row.Banner)
			}
			// Some ordinary notices place the entire schedule inside an inline image.
			inlineImages(row.Content, func(url string) {
				if len([]rune(d.Text)) < 100 || strings.Contains(url, "/upload/ann/") {
					add(url)
				}
			})
			if d.Text == "" && len(d.Images) == 0 {
				continue
			}
			if d.Title == "" {
				d.Title = g.Name + " · 图文公告 " + strconv.Itoa(row.ID)
			}
			result = append(result, d)
		}
	}
	if len(result) == 0 || len(refs) == 0 {
		return nil, errors.New("公告列表为空，保留上次结果")
	}
	return result, nil
}
func fetch(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return nil, e
	}
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("连接上游失败")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("上游 HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, errors.New("内容过大或读取失败")
	}
	return b, nil
}
func pullHoYo(ctx context.Context, client *http.Client, g Game) ([]Document, error) {
	list, e := fetch(ctx, client, g.endpoint("getAnnList"), 5<<20)
	if e != nil {
		return nil, e
	}
	body, e := fetch(ctx, client, g.endpoint("getAnnContent"), 12<<20)
	if e != nil {
		return nil, e
	}
	return decodeSource(g, list, body)
}

var multi = regexp.MustCompile(`(?:\d{4}[/年.-])?\d{1,2}[/月.-]\d{1,2}(?:日)?\s*\d{1,2}:\d{2}`)

func (d Document) priority() int {
	if d.Text == "" && len(d.Images) > 0 {
		return 4
	}
	if len(d.Images) > 0 && (d.Text == "" || len([]rune(d.Text)) < 80 || len(d.Images) > 1) {
		return 3
	}
	if len(multi.FindAllString(d.Text, 3)) >= 3 || strings.Contains(d.Text, "版本更新后") || strings.Contains(d.Title, "前瞻") || len([]rune(d.Text)) > 1200 {
		return 2
	}
	if len(d.Images) > 0 {
		return 2
	}
	return 1
}
func (a *App) ingest(g Game, batch []Document) error {
	t, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer t.Rollback()
	at := now()
	for _, d := range batch {
		if d.ID == "" || d.Game != g.ID {
			return errors.New("公告来源不匹配")
		}
		// The metadata and content endpoints may briefly disagree during a rollout.
		var rev int
		var ref string
		e = t.QueryRow(`SELECT rev,coalesce(json_extract(body,'$.Reference'),'') FROM doc_revisions
          WHERE doc=? ORDER BY rev DESC LIMIT 1`, d.ID).Scan(&rev, &ref)
		if e != nil && e != sql.ErrNoRows {
			return e
		}
		if d.Reference == "" {
			d.Reference = ref
		}
		if len(d.Images) > 0 {
			e = t.QueryRow(`SELECT coalesce(sum(changes),0) FROM poster_checks
                WHERE url IN (SELECT value FROM json_each(?))`, pack(d.Images)).Scan(&d.ImageRevision)
			if e != nil {
				return e
			}
		}
		body := pack(d)
		hash := digest(body)
		changed, err := t.Exec(`INSERT INTO docs(id,game,hash,body,priority,state,retry,updated,seen,note) VALUES(?,?,?,?,?,'queued',0,?,?,'首次采集，等待解析')
    ON CONFLICT(id) DO UPDATE SET hash=excluded.hash,body=excluded.body,priority=excluded.priority,state='queued',note='公告内容有更新，等待解析',retry=0,attempts=0,updated=excluded.updated,seen=excluded.seen WHERE docs.hash<>excluded.hash`,
			d.ID, g.ID, hash, body, d.priority(), at, at)
		if err != nil {
			return err
		}
		if n, err := changed.RowsAffected(); err != nil {
			return err
		} else if n != 0 {
			_, e = t.Exec(`INSERT INTO doc_revisions(doc,rev,at,body,original_title,original_content)
                VALUES(?,?,?,?,?,?)`, d.ID, rev+1, at, body, d.originalTitle, d.originalContent)
			if e != nil {
				return e
			}
		}
		if _, e = t.Exec("UPDATE docs SET seen=? WHERE id=?", at, d.ID); e != nil {
			return e
		}
	}
	_, e = t.Exec("INSERT OR REPLACE INTO sources VALUES(?,?,?,?,'')", g.ID, at, at, len(batch))
	if e != nil {
		return e
	}
	if e = t.Commit(); e == nil {
		notify(a.parse)
	}
	return e
}
func (a *App) syncLoop(ctx context.Context) {
	next := map[string]time.Time{}
	fails := map[string]int{}
	var force string
	for ctx.Err() == nil {
		cfg, _ := a.config()
		for _, g := range games {
			if g.ID != force {
				if time.Now().Before(next[g.ID]) {
					continue
				}
				var paused bool
				if err := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM paused_games WHERE game=?)", g.ID).Scan(&paused); err != nil || paused {
					continue
				}
			}
			docs, e := g.collect(ctx, a.media, g)
			if ctx.Err() != nil {
				return
			}
			if e == nil {
				if cfg.Enabled && cfg.Images && cfg.HasKey {
					a.checkPosters(ctx, docs)
				}
				e = a.ingest(g, docs)
			}
			if e != nil {
				log.Printf("%s sync: %v", g.ID, e)
				fails[g.ID] = min(6, fails[g.ID]+1)
				a.db.Exec(`INSERT INTO sources VALUES(?,?,0,0,?) ON CONFLICT(game) DO UPDATE SET checked=excluded.checked,err=excluded.err`, g.ID, now(), "同步失败，稍后自动重试")
				next[g.ID] = time.Now().Add(time.Minute * time.Duration(1<<(fails[g.ID]-1)))
			} else {
				fails[g.ID] = 0
				next[g.ID] = time.Now().Add(time.Minute * time.Duration(max(5, cfg.Interval)))
			}
		}
		notify(a.parse)
		force = ""
		select {
		case <-ctx.Done():
			return
		case <-a.wake:
			clear(next)
		case force = <-a.syncGame:
		case <-time.After(30 * time.Second):
		}
	}
}
