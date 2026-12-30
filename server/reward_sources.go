package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
)

// An observation concerns one code. Two codes in the same post may have
// different deadlines, and an official post can confirm an earlier Wiki row.
type rewardHit struct {
	value string
	codeSource
}

var (
	rewardMarker     = regexp.MustCompile(`兑换码|口令码|礼包码|兑换口令|福利码`)
	rewardPreview    = regexp.MustCompile(`前瞻|特别节目|特别直播|直播码|直播兑换|直播口令`)
	rewardExcluded   = regexp.MustCompile(`国际服|海外服|亚服|外服|私信|一人一码|专属兑换码|个人码|邀请码|仅限电脑端|仅限PC|抽奖|激活码|抽取幸运|示例|谨防|防诈|回归专属|每人一码|每人不同|兑换链接|请勿|仅供|领取资格`)
	rewardLong       = regexp.MustCompile(`永久有效|长期有效|长期通用|常驻兑换|常驻码|游戏内解谜`)
	rewardToken      = regexp.MustCompile(`(?:兑换码|口令码|礼包码|兑换口令|福利码)[ \t]*(?:为|是)?[：: \t\n]*[【「\[]?([\p{Han}A-Za-z0-9_-]{4,40})(?:[】」\]，。！!、,；; \t\r\n]|$)`)
	rewardLabel      = regexp.MustCompile(`(?:奖励内容|兑换奖励|礼包内容|奖励|赠礼)[：:][ \t]*([^\n。！]{1,95})`)
	rewardTime       = regexp.MustCompile(`(?:兑换有效期|兑换码有效期|兑换期限|兑换截止|兑换时间|领取时间|领取期限|有效期|兑换方式|失效时间|兑换码将于)[：:为自至 \t]*(?:即日起[至到~—-]*)?(` + dateRE + `)(?:\s*(?:至|到|~|～|—+|-)\s*(` + dateRE + `))?`)
	rewardNext       = regexp.MustCompile(`^[】」\]]?[ \t]*[、,，][ \t]*([【「\[]?)([\p{Han}A-Za-z0-9_-]{4,40})(?:[】」\]，。！!、,；; \t\r\n]|$)`)
	rewardPlainValue = regexp.MustCompile(`[A-Za-z0-9]`)
	rewardJunk       = regexp.MustCompile(`(?:点击|前往|开启|发放|使用|查看|时间|有效期|已失效|福利|兑换码|请|即可|领取|奖励|游戏|敬请|设置|失效|暂未|详见|稍后|截止|过期|上限|http)`)
	errRewardFormat  = errors.New("未识别来源格式")
)

func isPublicReward(value string) bool {
	return validCode(value) && !rewardJunk.MatchString(value) && !numericID(value)
}

func rewardDeadline(text string, at int64) (string, bool) {
	result := ""
	text = strings.NewReplacer("活动有效期", "活动时间", "道具有效期", "道具时效", "邮件有效期", "邮件时效").Replace(text)
	for _, m := range rewardTime.FindAllStringSubmatch(text, -1) {
		raw := m[1]
		if m[2] != "" {
			raw = m[2]
		}
		ts := timestamp(raw, sourceDate(at))
		if ts == "" || (result != "" && result != ts) {
			return "", false
		}
		result = ts
	}
	return result, true
}

func (f *codeFetch) officialRewards(ctx context.Context, src codeSource, text string, imgs []string) []rewardHit {
	full := src.Label + "\n" + text
	if src.At <= 0 || src.At > f.at || src.At < f.at-60*daySeconds || rewardPreview.MatchString(full) || rewardExcluded.MatchString(full) || codeStop.MatchString(full) || !rewardMarker.MatchString(full) {
		return nil
	}
	category := welfare
	if rewardLong.MatchString(full) {
		category = permanent
	}
	end, ok := rewardDeadline(text, src.At)
	if !ok {
		f.issue("兑换期限需核对")
		return nil
	}
	if end != "" {
		category = welfare
	}
	src.End, src.Category = end, category
	src.Method = "官方正文"
	if index := rewardMarker.FindStringIndex(text); index != nil {
		src.Evidence = cut(text[index[0]:], 320)
	}
	if m := rewardLabel.FindStringSubmatch(text); m != nil {
		src.Reward = strings.TrimSpace(m[1])
	}
	src.Withdrawn = codeWithdraw.MatchString(text)
	var codes []giftCode
	for _, m := range rewardToken.FindAllStringSubmatchIndex(text, 10) {
		prefix, v := text[m[0]:m[2]], text[m[2]:m[3]]
		if !isPublicReward(v) {
			continue
		}
		// Chinese prose after an unmarked mention is never a password.
		if !strings.ContainsAny(prefix, "【「[：:") && (!rewardPlainValue.MatchString(v) || !strings.ContainsAny(prefix, "为是")) {
			continue
		}
		// Only continue an explicit list. Never scan arbitrary words or
		// the rest of the post for additional codes.
		rest := text[m[3]:]
		for len(codes) < 10 {
			if !slices.ContainsFunc(codes, func(c giftCode) bool { return c.Value == v }) {
				codes = append(codes, giftCode{Value: v})
			}
			next := rewardNext.FindStringSubmatchIndex(rest)
			if next == nil {
				break
			}
			v = rest[next[4]:next[5]]
			if !isPublicReward(v) || next[2] == next[3] && codeWord.FindString(v) != v {
				break
			}
			rest = rest[next[5]:]
		}
	}
	o := codeObservation{codeSource: src, Codes: codes}
	if len(codes) == 0 || category == welfare && end == "" && len(imgs) > 0 {
		f.enrich(ctx, &o, full, imgs)
	}
	// A model may not turn a permanent-only search into an AI import
	// for another category. An explicit term is handled before enrichment.
	if category == permanent && o.End != "" {
		return nil
	}
	var hits []rewardHit
	for _, c := range o.Codes {
		if isPublicReward(c.Value) {
			hits = append(hits, rewardHit{c.Value, o.codeSource})
		}
	}
	return hits
}

var wikiGames = map[string][2]string{
	"ys": {"ys", "兑换码"}, "sr": {"sr", "兑换码"}, "zzz": {"zzz", "兑换码"},
	"planet": {"xbgd", "福利兑换码"}, "endfield": {"zmd", "兑换码"},
}
var (
	wikiComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	wikiIcon    = regexp.MustCompile(`\{\{图标\|([^|{}]+)\|([^|{}]+)\}\}`)
	wikiCN      = regexp.MustCompile(`(?m)^===\s*国服\s*===\s*$`)
	wikiStamp   = regexp.MustCompile(`^20\d\d[年./-]`)
	wikiOldGift = regexp.MustCompile(`(?s)<big>'''([a-zA-Z0-9_-]{4,40})'''</big><br>\s*''兑换时间：''([^<]+)<br>\s*''奖励：''([^<]+)<br>`)
)

func (f *codeFetch) wiki(ctx context.Context) ([]rewardHit, error) {
	info := wikiGames[f.game]
	site := "https://wiki.biligame.com/" + info[0] + "/"
	data, e := fetch(ctx, f.app.media, site+"api.php?action=parse&page="+url.QueryEscape(info[1])+"&prop=wikitext%7Crevid&format=json&formatversion=2", 4<<20)
	if e != nil {
		return nil, e
	}
	var j struct {
		Parse struct {
			Title, Wikitext string
			Revid           int64
		}
	}
	if json.Unmarshal(data, &j) != nil || j.Parse.Title != info[1] || j.Parse.Revid <= 0 {
		return nil, errRewardFormat
	}
	return parseWikiRewards(f.game, j.Parse.Wikitext, codeSource{Key: "bwiki", Community: true, Label: "BWIKI · " + info[1], URL: site + info[1], Method: "社区整理"}, f.at)
}

// Restrict the input to the first complete CN table under the expected
// heading. Never scan surrounding text, widgets, archived rows or other regions.
func parseWikiRewards(game, raw string, src codeSource, at int64) ([]rewardHit, error) {
	raw = wikiComment.ReplaceAllString(strings.ReplaceAll(raw, "\r", ""), "")
	var hits []rewardHit
	add := func(v, reward, term, origin string) {
		v = strings.TrimSpace(v)
		if !isPublicReward(v) || rewardPreview.MatchString(origin+reward+term) || rewardExcluded.MatchString(origin+reward+term) || codeStop.MatchString(origin+reward+term) {
			return
		}
		s := src
		s.Category = welfare
		s.Reward = cut(strings.TrimSpace(wikiIcon.ReplaceAllString(reward, "$1 × $2 ")), 120)
		if strings.ContainsAny(s.Reward, "{}[]<>") || strings.Contains(s.Reward, "http") {
			return
		}
		s.Evidence = cut(strings.Join([]string{v, origin, s.Reward, term}, " "), 240)
		switch {
		case wikiStamp.MatchString(term):
			s.End = timestamp(term, sourceDate(at))
			if s.End == "" {
				return
			}
			// Some pages describe a preview only in the accompanying expiry timeline.
			if game == "planet" && strings.Contains(raw, s.End[5:10]+" || 前瞻直播兑换码到期") {
				return
			}
		case term == "暂无" || term == "未知" || term == "未公布" || term == "每个账号仅限领取1次" || term == "永久有效" || term == "长期有效":
			if rewardLong.MatchString(origin+term) || game == "ys" && v == "yuanshen" || game == "sr" && v == "SR8888" {
				s.Category = permanent
			}
		default:
			return
		}
		hits = append(hits, rewardHit{v, s})
	}
	if game == "endfield" && !wikiCN.MatchString(raw) {
		matches := wikiOldGift.FindAllStringSubmatch(raw, -1)
		if len(matches) == 0 || rewardExcluded.MatchString(strings.ReplaceAll(raw, "仅限电脑端", "")) || rewardPreview.MatchString(raw) {
			return nil, errRewardFormat
		}
		for _, m := range matches {
			// Never roll last year's undated launch campaign into the next January.
			_, end, ok := strings.Cut(m[2], "~")
			if ok && wikiStamp.MatchString(strings.TrimSpace(end)) {
				add(m[1], m[3], strings.TrimSpace(end), "公测礼包")
			}
		}
		return hits, nil
	}
	var section string
	if game == "ys" {
		_, section, _ = strings.Cut(raw, "<h4> 有效的兑换码 </h4>")
	} else if pos := wikiCN.FindStringIndex(raw); pos != nil {
		section = raw[pos[1]:]
	}
	table, _, ok := strings.Cut(section, "|}")
	if !ok || !strings.Contains(table, "{|") || strings.Contains(table, "===") || !strings.Contains(table, "兑换码") || !strings.Contains(table, "奖励") {
		return nil, errRewardFormat
	}
	rows := strings.Split(table, "\n|-")
	if len(rows) < 2 {
		return nil, errRewardFormat
	}
	for _, r := range rows[1:] {
		line := strings.TrimSpace(r)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		parts := strings.Split(strings.ReplaceAll(line[1:], "\n|", "||"), "||")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		switch game {
		case "ys":
			if len(parts) == 4 && parts[3] == "{{颜色|绿|有效}}" {
				add(parts[1], parts[0], parts[2], "")
			}
		case "planet":
			if len(parts) == 3 && strings.HasPrefix(parts[0], "<code>") && strings.HasSuffix(parts[0], "</code>") {
				add(strings.TrimSuffix(parts[0][6:], "</code>"), parts[1], parts[2], "")
			}
		default:
			if len(parts) >= 5 && (parts[3] == "国服" || parts[3] == "通用") {
				add(parts[0], parts[2], parts[4], parts[1]+strings.Join(parts[5:], " "))
			}
		}
	}
	return hits, nil
}

func (f *codeFetch) hoyoRewards(ctx context.Context) ([]rewardHit, error) {
	ch := hoyoChannels[f.game]
	if f.game == "planet" {
		ch = hoyoChannel{"378227988", "10"}
	}
	list, e := f.hoyoPosts(ctx, ch)
	if e != nil {
		return nil, e
	}
	var hits []rewardHit
	for _, v := range list {
		p := v.Post
		id, at := jsonString(p.ID), jsonSeconds(p.Created)
		if jsonString(p.UID) != ch.uid || jsonString(p.Game) != ch.gids || !numericID(id) {
			continue
		}
		text, _, imgs := hoyoPostText(p.Structured)
		src := codeSource{Key: "post-" + id, At: at, URL: "https://www.miyoushe.com/" + f.game + "/article/" + id, Label: p.Subject}
		hits = append(hits, f.officialRewards(ctx, src, text, imgs)...)
	}
	return hits, nil
}

func (f *codeFetch) kuroRewards(ctx context.Context) ([]rewardHit, error) {
	seen := map[string]bool{}
	var hits []rewardHit
	for _, q := range []string{"兑换码", "活动定制头像", "礼包码", "口令码"} {
		var result struct{ PostList []kuroCodePost }
		if e := f.kuroRequest(ctx, "search/v2/post", url.Values{"keyword": {q}}, &result); e != nil {
			return hits, e
		}
		if result.PostList == nil {
			return hits, errRewardFormat
		}
		for _, p := range result.PostList {
			id, at, title := jsonString(p.PostID), jsonSeconds(p.CreateTimestamp), plain(p.PostTitle)
			if jsonString(p.UserID) != kuroAccount || !numericID(id) || seen[id] || at < f.at-60*daySeconds || at > f.at || rewardPreview.MatchString(title) || strings.Contains(title, "更新维护") || strings.Contains(title, "版本内容说明") {
				continue
			}
			if len(seen) >= 8 {
				break
			}
			seen[id] = true
			var detail struct {
				PostDetail struct {
					PostUserID  json.RawMessage
					PostContent []kuroFragment
				}
			}
			if e := f.kuroRequest(ctx, "getPostDetail", url.Values{"postId": {id}, "showOrderType": {"2"}, "isOnlyPublisher": {"1"}}, &detail); e != nil {
				return hits, e
			}
			if jsonString(detail.PostDetail.PostUserID) != kuroAccount {
				continue
			}
			text, imgs := kuroText(detail.PostDetail.PostContent)
			src := codeSource{Key: "post-" + id, At: at, Label: title, URL: "https://www.kurobbs.com/mc/post/" + id}
			hits = append(hits, f.officialRewards(ctx, src, text, imgs)...)
		}
	}
	return hits, nil
}

func rewardHTML(ctx context.Context, f *codeFetch, address string) (*xhtml.Node, error) {
	body, e := fetch(ctx, f.app.media, address, 3<<20)
	if e != nil {
		return nil, e
	}
	return xhtml.Parse(strings.NewReader(string(body)))
}
func nodeAttr(n *xhtml.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}
func nodeText(n *xhtml.Node) string {
	var b strings.Builder
	for v := range n.Descendants() {
		if v.Type == xhtml.TextNode {
			b.WriteString(v.Data)
		}
	}
	return strings.TrimSpace(b.String())
}

// Only the explicitly Chinese section and explicitly long term rows qualify.
func (f *codeFetch) wavesCommunity(ctx context.Context) ([]rewardHit, error) {
	const address = "https://gachage.win/zh/wuwa/codes/"
	doc, e := rewardHTML(ctx, f, address)
	if e != nil {
		return nil, e
	}
	for panel := range doc.Descendants() {
		if panel.Data != "section" || nodeAttr(panel, "data-panel") != "国服" {
			continue
		}
		var hits []rewardHit
		for row := range panel.Descendants() {
			v := nodeAttr(row, "data-code-row")
			if !isPublicReward(v) || strings.Contains(nodeAttr(row, "class"), "expired") || nodeAttr(row, "data-expires") != "" || !rewardLong.MatchString(nodeText(row)) {
				continue
			}
			src := codeSource{Key: "community", Label: "Gachage · 鸣潮国服", URL: address, Category: permanent, Community: true, Method: "社区整理", Evidence: cut(nodeText(row), 180)}
			for n := range row.Descendants() {
				if nodeAttr(n, "class") == "rewards" {
					src.Reward = cut(nodeText(n), 90)
				}
			}
			hits = append(hits, rewardHit{v, src})
		}
		return hits, nil
	}
	return nil, errRewardFormat
}

// Reuse already collected first-party notices. Do not hold a database cursor
// during optional model work, which uses the same connection for its budget.
func (f *codeFetch) noticeRewards(ctx context.Context) ([]rewardHit, error) {
	var last int64
	if f.app.db.QueryRow("SELECT success FROM sources WHERE game=?", f.game).Scan(&last) != nil || last <= 0 || last < f.at-daySeconds {
		return nil, errors.New("等待官方公告同步")
	}
	rows, e := f.app.db.QueryContext(ctx, `SELECT body, (SELECT at FROM doc_revisions WHERE doc=docs.id ORDER BY rev DESC LIMIT 1) AS observed
        FROM docs WHERE game=? AND seen>=? AND observed>=? ORDER BY observed DESC LIMIT 120`, f.game, last, f.at-60*daySeconds)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	type notice struct {
		doc Document
		at  int64
	}
	var docs []notice
	for rows.Next() {
		var n notice
		var raw string
		if e = rows.Scan(&raw, &n.at); e != nil {
			return nil, e
		}
		if json.Unmarshal([]byte(raw), &n.doc) != nil || n.doc.Game != f.game {
			return nil, errRewardFormat
		}
		docs = append(docs, n)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	var hits []rewardHit
	for _, n := range docs {
		d := n.doc
		if d.Reference != "" && (d.Reference < sourceDate(f.at-60*daySeconds) || d.Reference > sourceDate(f.at)) {
			continue
		}
		src := codeSource{Key: "notice-" + d.ID, At: n.at, Label: "官方公告 · " + d.Title}
		hits = append(hits, f.officialRewards(ctx, src, d.Text, nil)...)
	}
	return hits, nil
}

var tapGames = map[string]string{"roco": "188212", "ak": "70253", "endfield": "232326"}

func (f *codeFetch) tapRewards(ctx context.Context) ([]rewardHit, error) {
	base := "https://www.taptap.cn/app/" + tapGames[f.game]
	var ids []string
	for page := 1; page <= 2; page++ {
		address := base + "/topic?type=official"
		if page > 1 {
			address = base + "/topic?page=" + strconv.Itoa(page) + "&type=official"
		}
		doc, e := rewardHTML(ctx, f, address)
		if e != nil {
			return nil, e
		}
		count := 0
		for n := range doc.Descendants() {
			if n.Data != "a" || !slices.Contains(strings.Fields(nodeAttr(n, "class")), "moment-article__link") {
				continue
			}
			path, _, _ := strings.Cut(nodeAttr(n, "href"), "?")
			id, ok := strings.CutPrefix(path, "/moment/")
			if !ok || !numericID(id) {
				continue
			}
			count++
			label := nodeText(n)
			if !rewardPreview.MatchString(label) && (rewardMarker.MatchString(label) || strings.Contains(label, "魔法快报")) && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if count == 0 {
			for n := range doc.Descendants() {
				if n.Data == "meta" && nodeAttr(n, "name") == "aliyun_waf_aa" {
					return nil, errors.New("来源要求访问验证")
				}
			}
			return nil, errRewardFormat
		}
	}
	var hits []rewardHit
	for _, id := range ids[:min(len(ids), 6)] {
		address := "https://www.taptap.cn/moment/" + id
		doc, e := rewardHTML(ctx, f, address)
		if e != nil {
			return hits, e
		}
		found := false
		for n := range doc.Descendants() {
			if n.Data != "script" || nodeAttr(n, "type") != "application/ld+json" {
				continue
			}
			var post struct {
				Type                               string `json:"@type"`
				URL, Headline, Text, DatePublished string
				Author                             struct{ URL string }
			}
			if json.Unmarshal([]byte(nodeText(n)), &post) != nil || post.Type != "DiscussionForumPosting" || post.URL != address {
				continue
			}
			found = true
			if post.Author.URL != base {
				continue
			}
			dt, e := time.Parse(time.RFC3339, post.DatePublished)
			if e != nil {
				return hits, fmt.Errorf("官帖发布时间异常")
			}
			src := codeSource{Key: "tap-" + id, At: dt.Unix(), Label: post.Headline, URL: address}
			hits = append(hits, f.officialRewards(ctx, src, post.Text, nil)...)
			break
		}
		if !found {
			return nil, errRewardFormat
		}
	}
	return hits, nil
}
