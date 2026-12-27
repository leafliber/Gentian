package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

type revisionDiff struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type revisionItem struct {
	Revision      int            `json:"revision"`
	At            int64          `json:"at"`
	Title         string         `json:"title"`
	Text          string         `json:"text"`
	OriginalTitle string         `json:"originalTitle"`
	Original      string         `json:"original"`
	Images        []string       `json:"images"`
	Changes       []revisionDiff `json:"changes"`
}

// Keep context on either side of an edit, including when a paragraph was
// inserted or removed. Full snapshots remain available for detailed inspection.
func differences(old, d Document) []revisionDiff {
	var diffs []revisionDiff
	add := func(field, before, after string) {
		if before == after {
			return
		}
		a, b := []rune(before), []rune(after)
		left, right := 0, 0
		for left < min(len(a), len(b)) && a[left] == b[left] {
			left++
		}
		for right < min(len(a), len(b))-left && a[len(a)-1-right] == b[len(b)-1-right] {
			right++
		}
		snippet := func(v []rune) string {
			s := string(v[max(0, left-30):min(len(v), len(v)-right+30)])
			if left > 30 {
				s = "…" + s
			}
			if right > 30 {
				s += "…"
			}
			return s
		}
		diffs = append(diffs, revisionDiff{field, snippet(a), snippet(b)})
	}
	add("标题", old.Title, d.Title)
	add("正文", old.Text, d.Text)
	add("参考日期", old.Reference, d.Reference)
	add("封面", old.Cover, d.Cover)
	if !slices.Equal(old.Images, d.Images) {
		add("公告图片", strings.Join(old.Images, "\n"), strings.Join(d.Images, "\n"))
	} else if old.ImageRevision != d.ImageRevision {
		add("原地址图片更新", "累计变更 "+strconv.Itoa(old.ImageRevision)+" 次", "累计变更 "+strconv.Itoa(d.ImageRevision)+" 次")
	}
	return diffs
}

func (a *App) adminRevisions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p := filters(r)
	p.size = 5
	var total int
	if internal(w, a.db.QueryRow("SELECT count(*) FROM doc_revisions WHERE doc=?", id).Scan(&total)) {
		return
	}
	if total == 0 {
		http.NotFound(w, r)
		return
	}
	rows, e := a.db.Query(`SELECT v.rev,v.at,v.body,v.original_title,v.original_content,coalesce(prev.body,'{}')
        FROM doc_revisions v LEFT JOIN doc_revisions prev ON v.doc=prev.doc AND prev.rev=v.rev-1
        WHERE v.doc=? ORDER BY v.rev DESC LIMIT ? OFFSET ?`, id, p.size, (p.page-1)*p.size)
	if internal(w, e) {
		return
	}
	defer rows.Close()
	items := []revisionItem{}
	for rows.Next() {
		var v revisionItem
		var raw, prev string
		var d, old Document
		if internal(w, rows.Scan(&v.Revision, &v.At, &raw, &v.OriginalTitle, &v.Original, &prev)) ||
			internal(w, json.Unmarshal([]byte(raw), &d)) || internal(w, json.Unmarshal([]byte(prev), &old)) {
			return
		}
		v.Title, v.Text, v.Images = d.Title, d.Text, d.Images
		if v.Revision > 1 {
			v.Changes = differences(old, d)
		}
		items = append(items, v)
	}
	if !internal(w, rows.Err()) {
		p.respond(w, items, total)
	}
}
