package main

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

type kuroFragment struct {
	Content  string
	Children []kuroFragment
	URL      string
}

func kuroText(parts []kuroFragment) (string, []string) {
	var b strings.Builder
	var imgs []string
	for _, p := range parts {
		if p.Content != "" {
			b.WriteString(p.Content)
		} else if len(p.Children) > 0 {
			text, nested := kuroText(p.Children)
			imgs = append(imgs, nested...)
			b.WriteString(text)
		}
		if strings.HasPrefix(p.URL, "https://prod-alicdn-community.kurobbs.com/forum/") {
			imgs = append(imgs, p.URL)
		}
	}
	return b.String(), imgs
}

type kuroComment struct {
	UserID, CommentID, IsPublisher json.RawMessage
	CommentContent                 []kuroFragment
}
type kuroCodePost struct {
	UserID, PostID, CreateTimestamp json.RawMessage
	PostTitle                       string
}

func (f *codeFetch) kuroRequest(ctx context.Context, route string, args url.Values, out any) error {
	args.Set("gameId", "3")
	args.Set("pageIndex", "1")
	args.Set("pageSize", "20")
	return f.request(ctx, "https://api.kurobbs.com/forum/"+route, map[string]string{"source": "android", "devCode": "gentian", "version": "2.2.0"}, args, out)
}
func (f *codeFetch) kuro(ctx context.Context) {
	seen := map[string]bool{}
	var matches []kuroCodePost
	for _, q := range []string{"前瞻通讯", "前瞻通讯预告", "正式播出"} {
		var result struct{ PostList []kuroCodePost }
		if e := f.kuroRequest(ctx, "search/v2/post", url.Values{"keyword": {q}}, &result); e != nil {
			f.issue("库街区搜索" + e.Error())
			continue
		}
		if result.PostList == nil {
			f.issue("库街区搜索结构异常")
			continue
		}
		f.successes++
		for _, p := range result.PostList {
			id, ts := jsonString(p.PostID), jsonSeconds(p.CreateTimestamp)
			title := plain(p.PostTitle)
			if jsonString(p.UserID) != kuroAccount || !numericID(id) || seen[id] || ts < f.at-60*daySeconds || ts > f.at+300 ||
				!strings.Contains(title, "前瞻通讯") || codeVersion(title) == "" {
				continue
			}
			seen[id] = true
			p.PostTitle = title
			matches = append(matches, p)
		}
	}
	slices.SortFunc(matches, func(a, b kuroCodePost) int {
		return int(jsonSeconds(b.CreateTimestamp) - jsonSeconds(a.CreateTimestamp))
	})
	for _, p := range matches[:min(len(matches), 8)] {
		id, ts := jsonString(p.PostID), jsonSeconds(p.CreateTimestamp)
		title := p.PostTitle
		if ts < f.at-7*daySeconds && codeWait(f.at, f.drops) <= 60 {
			continue
		}
		o := codeObservation{Version: codeVersion(title), codeSource: codeSource{Key: "post-" + id, URL: "https://www.kurobbs.com/mc/post/" + id, Label: title, At: ts, Method: "官方预告"}}
		if strings.Contains(title, "回顾") {
			f.kuroComments(ctx, id, o)
			continue
		}
		o.Start = programmeStart(title, sourceDate(ts))
		o.Evidence = title
		if o.Start == "" && strings.Contains(title, "预告") {
			var detail struct {
				PostDetail struct {
					PostUserID  json.RawMessage
					PostContent []kuroFragment
				}
			}
			if e := f.kuroRequest(ctx, "getPostDetail", url.Values{"postId": {id}, "showOrderType": {"2"}, "isOnlyPublisher": {"1"}}, &detail); e != nil {
				f.issue("库街区预告" + e.Error())
				continue
			}
			if jsonString(detail.PostDetail.PostUserID) != kuroAccount {
				continue
			}
			text, _ := kuroText(detail.PostDetail.PostContent)
			o.Start = programmeStart(text, sourceDate(ts))
			o.Evidence = cut(text, 240)
		}
		if o.Start != "" {
			f.entries = append(f.entries, o)
		}
	}
}

func (f *codeFetch) kuroComments(ctx context.Context, id string, post codeObservation) {
	var res struct{ StickComments, HotComments, PostCommentList []kuroComment }
	if e := f.kuroRequest(ctx, "comment/getPostCommentListV2", url.Values{"postId": {id}, "sortType": {"1"}}, &res); e != nil {
		f.issue("库街区官方评论" + e.Error())
		return
	}
	if res.StickComments == nil && res.HotComments == nil && res.PostCommentList == nil {
		f.issue("库街区评论结构异常")
		return
	}
	seen := map[string]bool{}
	for _, group := range [][]kuroComment{res.StickComments, res.HotComments, res.PostCommentList} {
		for _, r := range group {
			cid := jsonString(r.CommentID)
			if !numericID(cid) || seen[cid] || jsonString(r.UserID) != kuroAccount || jsonString(r.IsPublisher) != "1" {
				continue
			}
			seen[cid] = true
			text, imgs := kuroText(r.CommentContent)
			if v := codeVersion(text); v != "" && v != post.Version {
				continue
			}
			o := post
			o.Key = "comment-" + cid
			codeText(&o, text)
			f.enrich(ctx, &o, text, imgs)
			// The public comment feed only supplies a day. The timestamp
			// on the parent post is not the release time of the codes.
			for i := range o.Codes {
				o.Codes[i].Released = 0
			}
			if len(o.Codes) > 0 || o.Withdrawn || o.End != "" {
				o.Method = "官方楼主评论 · " + o.Method
				f.entries = append(f.entries, o)
			}
		}
	}
}
