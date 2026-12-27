package main

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const uploadLimit = 8 << 20
const maxArtPixels = 24_000_000

type artFile struct {
	hash    string
	size    int64
	URL     string `json:"url"`
	Custom  bool   `json:"custom"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Updated int64  `json:"updated"`
}
type artPair struct {
	Icon  artFile `json:"icon"`
	Cover artFile `json:"cover"`
}
type gameArt struct {
	artPair
	Provider   string `json:"provider"`
	Release    string `json:"release"`
	Checked    int64  `json:"checked"`
	Success    int64  `json:"success"`
	Error      string `json:"error"`
	Refreshing bool   `json:"refreshing"`
}

func (a *App) artStatus() (map[string]*gameArt, error) {
	result := map[string]*gameArt{}
	a.artMu.RLock()
	for _, g := range games {
		provider := "米哈游启动器"
		if storeApps[g.ID] != 0 {
			provider = "国区 App Store"
		}
		_, active := a.artJobs.Load(g.ID)
		result[g.ID] = &gameArt{artPair: artPair{Icon: a.activeArt(g.ID, "icon"), Cover: a.activeArt(g.ID, "cover")}, Provider: provider, Refreshing: active}
	}
	a.artMu.RUnlock()
	meta, err := a.db.Query("SELECT game,checked,success,release,err FROM art_sync")
	if err != nil {
		return nil, err
	}
	defer meta.Close()
	for meta.Next() {
		var id, release, msg string
		var checked, success int64
		if err = meta.Scan(&id, &checked, &success, &release, &msg); err != nil {
			return nil, err
		}
		if g := result[id]; g != nil {
			g.Checked, g.Success, g.Release, g.Error = checked, success, release, msg
		}
	}
	return result, meta.Err()
}
func (a *App) listGames(w http.ResponseWriter, r *http.Request) {
	arts, err := a.artStatus()
	if internal(w, err) {
		return
	}
	type publicGame struct {
		Game
		Art artPair `json:"art"`
	}
	list := make([]publicGame, 0, len(games))
	for _, g := range games {
		list = append(list, publicGame{g, arts[g.ID].artPair})
	}
	respond(w, list)
}

func artParams(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	id, slot := r.PathValue("game"), r.PathValue("slot")
	if findGame(id).ID == "" || (slot != "cover" && slot != "icon") {
		fail(w, 404, "没有找到该游戏或图片类型")
		return "", "", false
	}
	return id, slot, true
}

func (a *App) serveArt(w http.ResponseWriter, r *http.Request) {
	id, slot, ok := artParams(w, r)
	if !ok {
		return
	}
	a.artMu.RLock()
	file := a.activeArt(id, slot)
	if file.URL == "" {
		a.artMu.RUnlock()
		http.NotFound(w, r)
		return
	}
	key := artKey{id, slot, file.Custom}
	path := a.artPath(key)
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	a.artMu.RUnlock()
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if internal(w, err) {
		return
	}
	defer f.Close()
	if r.URL.Query().Get("v") == file.hash {
		w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	}
	w.Header().Set("ETag", `"`+file.hash+`"`)
	w.Header().Set("Content-Type", key.mime())
	http.ServeContent(w, r, slot, time.Unix(file.Updated, 0), f)
}

type artImage struct {
	mime, hash    string
	width, height int
	data          []byte
}

// Decode and re-encode both uploads and official artwork. Limit dimensions
// before allocating and strip non-image content and metadata. Serializing
// decoding keeps the peak memory bounded even during a multi-game refresh.
func (a *App) prepareArt(raw []byte, slot string, official bool) (artImage, error) {
	var v artImage
	a.artDecode.Lock()
	defer a.artDecode.Unlock()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || format != "png" && format != "jpeg" && format != "webp" {
		return v, errors.New("请使用有效的 PNG、JPEG 或静态 WebP 图片")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 12000 || cfg.Height > 12000 || cfg.Width > maxArtPixels/cfg.Height {
		return v, errors.New("图片尺寸超过限制，最长边 12000 像素，总计最多 2400 万像素")
	}
	if official && (slot == "cover" && (cfg.Width < 400 || cfg.Width <= cfg.Height) || slot == "icon" && (cfg.Width < 48 || cfg.Height < 48 || cfg.Width > 2*cfg.Height || cfg.Height > 2*cfg.Width)) {
		return v, errors.New("上游图片尺寸异常")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return v, errors.New("图片数据损坏或格式不支持")
	}
	maxSide := 1600
	if slot == "icon" {
		maxSide = 384
	}
	width, height := cfg.Width, cfg.Height
	if longest := max(width, height); longest > maxSide {
		width, height = max(1, width*maxSide/longest), max(1, height*maxSide/longest)
		resized := image.NewNRGBA(image.Rect(0, 0, width, height))
		draw.ApproxBiLinear.Scale(resized, resized.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = resized
	}
	var buf bytes.Buffer
	if slot == "icon" {
		v.mime = "image/png"
		err = png.Encode(&buf, img)
	} else {
		v.mime = "image/jpeg"
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		return v, errors.New("图片编码失败")
	}
	v.data, v.hash, v.width, v.height = buf.Bytes(), artHash(buf.Bytes()), width, height
	return v, nil
}

func (a *App) uploadArt(w http.ResponseWriter, r *http.Request) {
	id, slot, ok := artParams(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil || len(raw) > uploadLimit {
		fail(w, 413, "单张图片不能超过 8 MiB")
		return
	}
	img, err := a.prepareArt(raw, slot, false)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if !internal(w, a.saveArt(id, slot, true, img)) {
		respond(w, true)
	}
}
func (a *App) resetArt(w http.ResponseWriter, r *http.Request) {
	id, slot, ok := artParams(w, r)
	if !ok {
		return
	}
	err := a.resetCustom(id, slot)
	if !internal(w, err) {
		respond(w, true)
	}
}
func (a *App) refreshArt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("game")
	if findGame(id).ID == "" {
		fail(w, 404, "没有找到该游戏")
		return
	}
	err := a.updateArt(r.Context(), id, &artBatch{}, true)
	if errors.Is(err, errArtBusy) {
		fail(w, 409, err.Error())
		return
	}
	if err != nil {
		fail(w, 502, "刷新未全部完成，已保留可用图片。"+strings.TrimSpace(err.Error()))
		return
	}
	respond(w, true)
}
