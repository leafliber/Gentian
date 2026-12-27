package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const launcherURL = "https://hyp-api.mihoyo.com/hyp/hyp-connect/api/getGames?launcher_id=jGHBHlcOq1&language=zh-cn"

var launcherGames = map[string]string{"ys": "hk4e_cn", "sr": "hkrpg_cn", "zzz": "nap_cn", "planet": "hyg_cn"}
var storeApps = map[string]int64{"ak": 1454663939, "endfield": 6753859465, "ww": 6450693428, "roco": 6478654994}

type artLinks struct {
	icon, cover, release string
}
type launcherCatalog struct {
	links map[string]artLinks
	err   error
}

// A pass over the four MiHoYo games shares one launcher directory request.
func (l *launcherCatalog) load(ctx context.Context, c *http.Client) error {
	raw, err := fetch(ctx, c, launcherURL, 1<<20)
	if err != nil {
		return err
	}
	type link struct{ URL string }
	var response struct {
		Retcode int
		Data    struct {
			Games []struct {
				Biz     string
				Display struct{ Icon, Background, Thumbnail link }
			}
		}
	}
	if json.Unmarshal(raw, &response) != nil || response.Retcode != 0 || len(response.Data.Games) == 0 {
		return errors.New("启动器目录暂时不可用")
	}
	for _, row := range response.Data.Games {
		d := row.Display
		if d.Background.URL == "" {
			d.Background = d.Thumbnail
		}
		l.links[row.Biz] = artLinks{icon: d.Icon.URL, cover: d.Background.URL}
	}
	return nil
}
func artURL(id, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Host != u.Hostname() || u.Fragment != "" {
		return false
	}
	if storeApps[id] != 0 {
		return strings.HasSuffix(u.Host, ".mzstatic.com") && strings.HasPrefix(u.Path, "/image/")
	}
	return launcherGames[id] != "" && u.Host == "launcher-webstatic.mihoyo.com"
}
func lookupArt(ctx context.Context, c *http.Client, id string, l *launcherCatalog) (artLinks, error) {
	if biz := launcherGames[id]; biz != "" {
		if l.links == nil {
			l.links = map[string]artLinks{}
			l.err = l.load(ctx, c)
		}
		if l.err != nil {
			return artLinks{}, l.err
		}
		if v, ok := l.links[biz]; ok {
			return v, nil
		}
		return artLinks{}, errors.New("启动器未提供该游戏的图片")
	}
	app := storeApps[id]
	if app == 0 {
		return artLinks{}, errors.New("未配置图片来源")
	}
	raw, err := fetch(ctx, c, fmt.Sprintf("https://itunes.apple.com/lookup?id=%d&country=cn", app), 2<<20)
	if err != nil {
		return artLinks{}, err
	}
	var response struct {
		Results []struct {
			TrackID                               int64
			ArtworkURL512, ArtworkURL100, Version string
			ScreenshotURLs                        []string
		}
	}
	if json.Unmarshal(raw, &response) != nil || len(response.Results) != 1 || response.Results[0].TrackID != app {
		return artLinks{}, errors.New("国区商店未返回匹配的游戏")
	}
	item := response.Results[0]
	links := artLinks{icon: item.ArtworkURL512, release: cut(item.Version, 60)}
	if links.icon == "" {
		links.icon = item.ArtworkURL100
	}
	for _, s := range item.ScreenshotURLs {
		if !artURL(id, s) {
			continue
		}
		u, _ := url.Parse(s)
		// The lookup response defaults to a small thumbnail. Keep the same
		// store asset ID and request the landscape size for the library.
		if strings.HasPrefix(u.Path, "/image/thumb/") {
			u.Path = u.Path[:strings.LastIndex(u.Path, "/")+1] + "1440x810bb.jpg"
			u.RawPath = ""
		}
		links.cover = u.String()
		break
	}
	return links, nil
}

var errArtBusy = errors.New("该游戏正在刷新图片")
var errArtDB = errors.New("无法读写图片缓存")

// Read the same reviewed, deduplicated calendar as the public site once per
// pass. A cross-checked version can still be tentative in the parser's rows.
type artBatch struct {
	catalog   launcherCatalog
	schedules []Event
}

// The two nearest confirmed patch boundaries form the signal: publishing
// maintenance, rescheduling it and reaching it all wake the image refresh.
// Periodic checks also cover games with no maintenance date or late store art.
func artSignal(schedules []Event, id string, at int64) string {
	var last, next string
	for _, ev := range schedules {
		if ev.Game != id || ev.Kind != "version" || ev.Tentative || ev.Cancelled || ev.Start == "" {
			continue
		}
		when, err := time.Parse(time.RFC3339, ev.Start)
		if len(ev.Start) == 10 {
			when, err = time.ParseInLocation(time.DateOnly, ev.Start, cn)
		}
		if err != nil {
			continue
		}
		value := fmt.Sprintf("%s/%d/%s", ev.ID, ev.Sequence, ev.Start)
		if when.Unix() > at {
			next = value
			break
		}
		last = value
	}
	return last + "|" + next
}

func (a *App) updateArt(ctx context.Context, id string, batch *artBatch, force bool) error {
	if _, busy := a.artJobs.LoadOrStore(id, true); busy {
		return errArtBusy
	}
	defer a.artJobs.Delete(id)
	start := now()
	if batch.schedules == nil {
		events, err := a.allEvents()
		if err != nil {
			return errArtDB
		}
		batch.schedules = events
	}
	signal := artSignal(batch.schedules, id, start)
	var current string
	var retry int64
	var failures int
	var paused bool
	err := a.db.QueryRow(`SELECT coalesce(s.signal,''),coalesce(s.retry,0),coalesce(s.failures,0),
 EXISTS(SELECT 1 FROM paused_games WHERE game=?) FROM (SELECT 1) LEFT JOIN art_sync s ON s.game=?`, id, id).Scan(&current, &retry, &failures, &paused)
	if err != nil {
		return errArtDB
	}
	if !force && (paused || signal == current && start < retry) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	links, err := lookupArt(ctx, a.media, id, &batch.catalog)
	var messages []string
	if err != nil {
		messages = append(messages, err.Error())
	} else {
		for _, item := range []struct{ slot, label, url string }{{"icon", "图标", links.icon}, {"cover", "背景", links.cover}} {
			if !artURL(id, item.url) {
				messages = append(messages, item.label+"来源无效")
				continue
			}
			raw, e := fetch(ctx, a.media, item.url, 16<<20)
			if e == nil {
				var img artImage
				img, e = a.prepareArt(raw, item.slot, true)
				if e == nil && a.saveArt(id, item.slot, false, img) != nil {
					return errArtDB
				}
			}
			if e != nil {
				messages = append(messages, item.label+"获取失败，"+e.Error())
			}
		}
	}
	checked := now()
	success := checked
	retry = checked + 6*3600
	if len(messages) > 0 {
		success = 0
		failures = min(failures+1, 7)
		retry = checked + int64(300<<(failures-1))
	} else {
		failures = 0
	}
	msg := strings.Join(messages, "。")
	_, err = a.db.Exec(`INSERT INTO art_sync(game,checked,success,signal,release,retry,failures,err)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(game) DO UPDATE SET
 checked=excluded.checked,success=max(art_sync.success,excluded.success),signal=excluded.signal,
 release=CASE WHEN excluded.success>0 THEN excluded.release ELSE art_sync.release END,
 retry=excluded.retry,failures=excluded.failures,err=excluded.err`, id, checked, success, signal, links.release, retry, failures, msg)
	if err != nil {
		return errArtDB
	}
	if msg != "" {
		return errors.New(msg)
	}
	return nil
}

func (a *App) artLoop(ctx context.Context) {
	for ctx.Err() == nil {
		batch := &artBatch{}
		for _, g := range games {
			if ctx.Err() != nil {
				return
			}
			if err := a.updateArt(ctx, g.ID, batch, false); err != nil && ctx.Err() == nil && !errors.Is(err, errArtBusy) {
				log.Printf("%s artwork: %v", g.ID, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}
