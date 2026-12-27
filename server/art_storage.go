package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
)

// Each slot has at most one uploaded file and one replaceable upstream file.
// Their contents are authoritative. No file paths or duplicate image bytes
// need to be kept in the database.
type artKey struct {
	game, slot string
	custom     bool
}

func (s storage) artPath(k artKey) string {
	area, name := "cache", "icon.png"
	if k.custom {
		area = "uploads"
	}
	if k.slot == "cover" {
		name = "cover.jpg"
	}
	return filepath.Join(s.dir, area, "games", k.game, name)
}
func (k artKey) mime() string {
	if k.slot == "cover" {
		return "image/jpeg"
	}
	return "image/png"
}
func (k artKey) valid() bool {
	return findGame(k.game).ID != "" && (k.slot == "cover" || k.slot == "icon")
}
func artHash(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
func (k artKey) info(hash string, w, h int, updated, size int64) artFile {
	return artFile{URL: "/api/v1/games/" + k.game + "/art/" + k.slot + "?v=" + hash,
		Custom: k.custom, Width: w, Height: h, Updated: updated, hash: hash, size: size}
}

func (s storage) readArt(k artKey) (artFile, error) {
	path := s.artPath(k)
	st, err := regularFile(path)
	if err != nil || st == nil {
		return artFile{}, err
	}
	if st.Size() > 16<<20 {
		return artFile{}, errors.New("unexpected image size")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return artFile{}, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != k.mime() || max(cfg.Width, cfg.Height) > 1600 {
		return artFile{}, errors.New("invalid stored artwork")
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return artFile{}, err
	}
	if st.Mode().Perm() != 0600 {
		if err = os.Chmod(path, 0600); err != nil {
			return artFile{}, err
		}
	}
	return k.info(artHash(data), cfg.Width, cfg.Height, st.ModTime().Unix(), st.Size()), nil
}

func (a *App) loadArtwork() error {
	a.artIndex = map[artKey]artFile{}
	for _, game := range games {
		missing := false
		for _, custom := range []bool{true, false} {
			dir := filepath.Dir(a.artPath(artKey{game.ID, "icon", custom}))
			if st, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
				if !custom {
					missing = true
				}
				continue
			} else if err != nil {
				return err
			} else if !st.IsDir() {
				return fmt.Errorf("invalid image directory %s", dir)
			}
			if err := privateDir(dir); err != nil {
				return err
			}
			for _, slot := range []string{"icon", "cover"} {
				k := artKey{game.ID, slot, custom}
				file, err := a.readArt(k)
				if err != nil {
					log.Printf("unavailable game image %s: %v", a.artPath(k), err)
				}
				if file.URL != "" {
					a.artIndex[k] = file
				} else if !custom {
					missing = true
				}
			}
		}
		if missing {
			// Clearing the official cache should not force a six-hour wait.
			if _, err := a.db.Exec("UPDATE art_sync SET retry=0 WHERE game=? AND err=''", game.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) activeArt(id, slot string) artFile {
	// Callers hold artMu for reading.
	if f, ok := a.artIndex[artKey{id, slot, true}]; ok {
		return f
	}
	return a.artIndex[artKey{id, slot, false}]
}
func (a *App) saveArt(id, slot string, custom bool, img artImage) error {
	k := artKey{id, slot, custom}
	if !k.valid() || k.mime() != img.mime {
		return errors.New("invalid artwork target")
	}
	path := a.artPath(k)
	a.artMu.Lock()
	defer a.artMu.Unlock()
	if err := privateDir(filepath.Dir(path)); err != nil {
		return err
	}
	st, err := regularFile(path)
	if err != nil {
		return err
	}
	if old, ok := a.artIndex[k]; ok && st != nil && old.hash == img.hash && old.size == st.Size() && old.Updated == st.ModTime().Unix() {
		return nil
	}
	updated := now()
	if err = writePrivate(path, img.data, updated); err != nil {
		return err
	}
	a.artIndex[k] = k.info(img.hash, img.width, img.height, updated, int64(len(img.data)))
	return nil
}
func (a *App) resetCustom(id, slot string) error {
	a.artMu.Lock()
	defer a.artMu.Unlock()
	k := artKey{id, slot, true}
	if !k.valid() {
		return errors.New("invalid artwork target")
	}
	if err := os.Remove(a.artPath(k)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(a.artIndex, k)
	return nil
}
