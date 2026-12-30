package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type hoyoChannel struct{ uid, gids string }

var hoyoChannels = map[string]hoyoChannel{"ys": {"75276539", "2"}, "sr": {"288909600", "6"}, "zzz": {"152039148", "8"}}

const kuroAccount = "10012001"

func supportsCodes(game string) bool { return game == "ww" || hoyoChannels[game].uid != "" }

var (
	codeChars       = regexp.MustCompile(`^[\p{Han}A-Za-z0-9_-]{4,40}$`)
	codeWord        = regexp.MustCompile(`[A-Za-z0-9_-]{6,40}`)
	codeBracket     = regexp.MustCompile(`[【「\[]([\p{Han}A-Za-z0-9_-]{4,40})[】」\]]`)
	codeContext     = regexp.MustCompile(`(?:前瞻(?:直播|特别节目|节目|通讯)|版本特别节目)`)
	codeStop        = regexp.MustCompile(`(?i)(?:一次性|专属兑换码|私信领取|仅限海外|国际服专用|抽奖兑换码|每人不同|一人一码|仅限外服|个人兑换码|抽奖资格)`)
	codePlaceholder = regexp.MustCompile(`(?i)^(?:待公布|稍后公布|敬请期待|立即领取|点击领取|前往兑换|前往领取|直播间|兑换中心|复制兑换码|undefined|null|placeholder|comingsoon|xxxxx+|` + dateRE + `)$`)
	codeWithdraw    = regexp.MustCompile(`(?:本次|本场|全部)?兑换码(?:已|现已|确认)?(?:撤回|作废|取消发放)`)
	codeDeadline    = regexp.MustCompile(`(?:兑换码|兑换有效期|有效期|兑换期限|兑换截止)[^\d。！？\n]{0,24}(` + dateRE + `)(?:\s*(?:前|失效|过期|截止|结束))?`)
	codeStart       = regexp.MustCompile(`(?:将于|定于|改至|调整至|直播时间[：: ]*)(?:(20\d\d)年)?(\d{1,2})月(\d{1,2})日(?:[（(][^）)]{1,10}[）)])?\s*(\d{1,2})[：:](\d{2})`)
	liveAct         = regexp.MustCompile(`[?&]act_id=([a-zA-Z0-9_-]{6,64})(?:&|$|["\\#])`)
)

func validCode(v string) bool {
	return codeChars.MatchString(v) && strings.Trim(v, "-_") != "" && !codePlaceholder.MatchString(v)
}
func jsonString(v json.RawMessage) string { return strings.Trim(string(v), "\"") }
func jsonSeconds(v json.RawMessage) int64 {
	n, _ := strconv.ParseInt(jsonString(v), 10, 64)
	if n > 1e12 {
		n /= 1000
	}
	return n
}
func sourceDate(seconds int64) string { return time.Unix(seconds, 0).In(cn).Format(time.DateOnly) }
func programmeStart(s, ref string) string {
	m := codeStart.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	y := ""
	if m[1] != "" {
		y = m[1] + "/"
	}
	return timestamp(y+m[2]+"/"+m[3]+" "+m[4]+":"+m[5], ref)
}
func codeText(o *codeObservation, s string) {
	if !strings.Contains(s, "兑换码") || codeStop.MatchString(s) {
		return
	}
	o.Withdrawn = codeWithdraw.MatchString(s)
	o.Method = "官方正文"
	idx := strings.Index(s, "兑换码")
	o.Evidence = cut(s[idx:], 380)
	o.End = codeExpiryText(s[idx:], o.At)
	if o.Withdrawn {
		return
	}
	// Only read the contiguous code list after the marker. Never use a
	// clipped preview, a URL, a UID or another paragraph as a code.
	section := s[idx+len("兑换码"):]
	if prefix := cut(section, 360); len(prefix) < len(section) {
		// Mark a clipped token as invalid rather than publishing its prefix.
		section = prefix + "…"
	}
	for _, sep := range []string{"请查收", "有效期", "失效", "兑换期限", "兑换方式", "兑换时间", "http", "。", "！", "*兑换码"} {
		section, _, _ = strings.Cut(section, sep)
	}
	seen := map[string]bool{}
	add := func(v string) {
		if !validCode(v) || seen[v] || len(seen) >= 10 {
			return
		}
		seen[v] = true
		o.Codes = append(o.Codes, giftCode{Value: v, Released: o.At})
	}
	for _, m := range codeBracket.FindAllStringSubmatch(section, -1) {
		if !strings.ContainsAny(m[1], "兑换有效奖励直播领取") {
			add(m[1])
		}
	}
	for _, word := range strings.FieldsFunc(section, func(r rune) bool { return strings.ContainsRune(" \n\t\r：:【】「」[]、,，;；()（）*。", r) }) {
		if codeWord.FindString(word) == word && len(word) >= 6 && strings.ContainsAny(word, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
			add(word)
		}
	}
}

func codeExpiryText(s string, at int64) string {
	var end string
	for _, m := range codeDeadline.FindAllStringSubmatch(s, -1) {
		if !strings.Contains(m[0], "有效") && !strings.Contains(m[0], "截止") && !strings.Contains(m[0], "失效") && !strings.Contains(m[0], "过期") && !strings.Contains(m[0], "期限") && !strings.HasSuffix(m[0], "前") {
			continue
		}
		if strings.Contains(m[0], "版本") || strings.Contains(m[0], "活动") {
			continue
		}
		ts := timestamp(m[1], sourceDate(at))
		if ts != "" && ts >= sourceDate(at-daySeconds) && ts <= sourceDate(at+61*daySeconds) {
			if end != "" && end != ts && !strings.Contains(m[0], "延长") && !strings.Contains(m[0], "调整") {
				return ""
			}
			end = ts
		}
	}
	return end
}

type codeFetch struct {
	app       *App
	game      string
	at        int64
	drops     []codeDrop
	entries   []codeObservation
	issues    []string
	successes int
	retryAt   int64
}

func (f *codeFetch) issue(s string) {
	if !slices.Contains(f.issues, s) {
		f.issues = append(f.issues, s)
	}
}
func (f *codeFetch) request(ctx context.Context, endpoint string, headers map[string]string, form url.Values, out any) error {
	if f.retryAt > f.at {
		return errors.New("限流中")
	}
	child, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	method := "GET"
	var body io.Reader
	if form != nil {
		method = "POST"
		body = strings.NewReader(form.Encode())
	}
	req, e := http.NewRequestWithContext(child, method, endpoint, body)
	if e != nil {
		return e
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, e := f.app.media.Do(req)
	if e != nil {
		return errors.New("连接失败")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		f.retryAt = f.at + 120
		raw := res.Header.Get("Retry-After")
		if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil {
			f.retryAt = max(f.retryAt, f.at+seconds)
		} else if until, err := http.ParseTime(raw); err == nil {
			f.retryAt = max(f.retryAt, until.Unix())
		}
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var reply struct {
		Retcode *int
		Code    int
		Data    json.RawMessage
	}
	if json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&reply) != nil {
		return errors.New("响应格式异常")
	}
	if form != nil && reply.Code != 200 {
		return fmt.Errorf("业务码 %d", reply.Code)
	}
	if form == nil {
		if reply.Retcode == nil {
			return errors.New("缺少状态")
		}
		if *reply.Retcode != 0 {
			return fmt.Errorf("业务码 %d", *reply.Retcode)
		}
	}
	if string(reply.Data) == "null" || json.Unmarshal(reply.Data, out) != nil {
		return errors.New("缺少数据")
	}
	return nil
}
func addLiveID(links *[]string, raw string) {
	if v, e := url.QueryUnescape(raw); e == nil {
		raw = v
	}
	if !strings.Contains(raw, "/bbs/event/live/") {
		return
	}
	for _, match := range liveAct.FindAllStringSubmatch(raw, -1) {
		if !slices.Contains(*links, match[1]) {
			*links = append(*links, match[1])
		}
	}
}
func hoyoPostText(raw string) (string, []string, []string) {
	var data []struct {
		Insert     json.RawMessage
		Attributes struct{ Link string }
	}
	if json.Unmarshal([]byte(raw), &data) != nil {
		return "", nil, nil
	}
	var text strings.Builder
	var links, images []string
	for _, item := range data {
		var s string
		if json.Unmarshal(item.Insert, &s) == nil {
			text.WriteString(s)
		} else {
			var img struct{ Image string }
			if json.Unmarshal(item.Insert, &img) == nil && strings.HasPrefix(img.Image, "https://upload-bbs.miyoushe.com/upload/") {
				images = append(images, img.Image)
			}
		}
		addLiveID(&links, item.Attributes.Link)
	}
	return text.String(), links, images
}

// Recheck the known official room during the programme. Look up navigation
// and recaps again every five minutes, or when a room has become unavailable.
func (f *codeFetch) refreshRoom(ctx context.Context, ch hoyoChannel) bool {
	if f.at/60%5 == 0 {
		return false
	}
	for _, d := range f.drops {
		if d.Anchor > f.at+600 || d.Anchor < f.at-7200 {
			continue
		}
		for _, s := range d.Sources {
			if s.Room == "" || s.Key != "live-"+s.Room {
				continue
			}
			f.live(ctx, ch, s.Room)
			return f.successes > 0 || f.retryAt > 0
		}
	}
	return false
}

func (f *codeFetch) hoyo(ctx context.Context, ch hoyoChannel) {
	var acts []string
	type recap struct {
		observation codeObservation
		text        string
		images      []string
	}
	var recaps []recap
	var nav struct {
		Navigator []struct {
			Path string `json:"app_path"`
		}
		Carousels json.RawMessage
	}
	if e := f.request(ctx, "https://bbs-api.mihoyo.com/apihub/api/home/new?gids="+ch.gids, map[string]string{"x-rpc-client_type": "2"}, nil, &nav); e != nil {
		f.issue("米游社导航" + e.Error())
	} else {
		for _, v := range nav.Navigator {
			addLiveID(&acts, v.Path)
		}
		addLiveID(&acts, strings.ReplaceAll(string(nav.Carousels), `\u0026`, "&"))
	}
	list, e := f.hoyoPosts(ctx, ch)
	if e != nil {
		f.issue("米游社动态" + e.Error())
	} else {
		f.successes++
		for _, v := range list {
			p := v.Post
			id, at := jsonString(p.ID), jsonSeconds(p.Created)
			if jsonString(p.UID) != ch.uid || jsonString(p.Game) != ch.gids || !numericID(id) || at < f.at-60*daySeconds || at > f.at+300 || !codeContext.MatchString(p.Subject) {
				continue
			}
			text, ids, imgs := hoyoPostText(p.Structured)
			if text == "" && len(imgs) == 0 {
				continue
			}
			version := codeVersion(p.Subject)
			if version == "" {
				continue
			}
			o := codeObservation{Version: version, codeSource: codeSource{Key: "post-" + id, At: at, URL: "https://www.miyoushe.com/" + f.game + "/article/" + id, Label: p.Subject}}
			if len(ids) == 1 {
				o.Room = ids[0]
			}
			for _, act := range ids {
				if !slices.Contains(acts, act) {
					acts = append(acts, act)
				}
			}
			if strings.Contains(p.Subject, "预告") || strings.Contains(p.Subject, "预览") {
				o.Start = programmeStart(text, sourceDate(at))
				o.Evidence = cut(text, 180)
			} else {
				codeText(&o, text)
				recaps = append(recaps, recap{o, text, imgs})
				continue
			}
			if o.Start != "" {
				f.entries = append(f.entries, o)
			}
		}
	}
	for _, d := range f.drops {
		if d.Anchor < f.at-daySeconds {
			continue
		}
		for _, s := range d.Sources {
			if s.Room != "" && !slices.Contains(acts, s.Room) {
				acts = append(acts, s.Room)
			}
		}
	}
	for _, id := range acts[:min(3, len(acts))] {
		f.live(ctx, ch, id)
	}
	// Do not let optional OCR starve the authoritative live endpoint.
	for _, r := range recaps {
		o := r.observation
		f.enrich(ctx, &o, r.text, r.images)
		if o.End != "" || len(o.Codes) > 0 || o.Withdrawn {
			f.entries = append(f.entries, o)
		}
	}
}
func (f *codeFetch) live(ctx context.Context, ch hoyoChannel, id string) {
	headers := map[string]string{"x-rpc-act_id": id}
	var index struct {
		Streamer struct{ AID json.RawMessage }
		Live     struct {
			Title, Start string
			Ver          string `json:"code_ver"`
		}
	}
	const root = "https://api-takumi.mihoyo.com/event/miyolive/"
	if e := f.request(ctx, root+"index", headers, nil, &index); e != nil {
		if !strings.Contains(e.Error(), "-500012") {
			f.issue("直播间" + e.Error())
		}
		return
	}
	l := index.Live
	version := codeVersion(l.Title)
	dt, e := time.ParseInLocation("2006-01-02 15:04:05", l.Start, cn)
	if jsonString(index.Streamer.AID) != ch.uid || (!strings.Contains(l.Title, "前瞻") && !strings.Contains(l.Title, "特别直播") && !strings.Contains(l.Title, "特别节目")) || e != nil || dt.Unix() < f.at-60*daySeconds {
		return
	}
	// A short title is only attributable to an explicitly linked official preview.
	for _, prev := range f.entries {
		if prev.Room != id || prev.Start == "" || prev.anchor()-dt.Unix() > 7200 || dt.Unix()-prev.anchor() > 7200 {
			continue
		}
		if version != "" && version != prev.Version {
			f.issue("直播间与预告版本不一致")
			return
		}
		version = prev.Version
	}
	for _, d := range f.drops {
		if d.Anchor < dt.Unix()-7200 || d.Anchor > dt.Unix()+7200 || !d.hasSource("live-"+id) {
			continue
		}
		if version != "" && version != d.Version {
			f.issue("直播间版本变更，等待核对")
			return
		}
		version = d.Version
	}
	if version == "" {
		return
	}
	key := "live-" + id
	o := codeObservation{Version: version, codeSource: codeSource{Key: key, Room: id, Label: l.Title, URL: "https://webstatic.mihoyo.com/bbs/event/live/index.html?act_id=" + id, At: dt.Unix(), Method: "米游社直播间"}}
	if dt.Unix() > f.at+2*3600 || l.Ver == "" {
		f.entries = append(f.entries, o)
		return
	}
	var response struct {
		List []struct {
			Code, Title string
			At          json.RawMessage `json:"to_get_time"`
		} `json:"code_list"`
	}
	if e = f.request(ctx, root+"refreshCode?version="+url.QueryEscape(l.Ver)+"&time="+strconv.FormatInt(f.at, 10), headers, nil, &response); e != nil {
		f.issue("直播兑换码" + e.Error())
		return
	}
	if response.List == nil {
		f.issue("直播兑换码结构异常")
		return
	}
	f.successes++
	for _, v := range response.List {
		released := jsonSeconds(v.At)
		value := strings.TrimSpace(v.Code)
		if !validCode(value) || released > f.at || released <= 0 && dt.Unix() > f.at || codeStop.MatchString(v.Title) {
			continue
		}
		if released < 0 {
			continue
		}
		o.Codes = append(o.Codes, giftCode{Value: value, Reward: cut(plain(v.Title), 120), Released: released})
	}
	f.entries = append(f.entries, o)
}

type hoyoPost struct {
	Post struct {
		UID        json.RawMessage
		Game       json.RawMessage `json:"game_id"`
		ID         json.RawMessage `json:"post_id"`
		Subject    string
		Structured string          `json:"structured_content"`
		Created    json.RawMessage `json:"created_at"`
	}
}

func (f *codeFetch) hoyoPosts(ctx context.Context, ch hoyoChannel) ([]hoyoPost, error) {
	var list struct{ List []hoyoPost }
	if e := f.request(ctx, "https://bbs-api.miyoushe.com/post/wapi/userPost?uid="+ch.uid+"&size=50", map[string]string{"Referer": "https://www.miyoushe.com/"}, nil, &list); e != nil {
		return nil, e
	}
	if len(list.List) == 0 {
		return nil, errors.New("为空")
	}
	return list.List, nil
}
