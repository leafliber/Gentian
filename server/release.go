package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// A managed candidate starts without background jobs or public traffic.
// Only a Docker exec command can persist the activation decision. The marker
// is deliberately excluded from snapshots.
type releaseGate struct {
	active atomic.Bool
	marker string
	id     string
}

func newGate(dir string) *releaseGate {
	g := &releaseGate{marker: filepath.Join(dir, ".activated"), id: os.Getenv("GENTIAN_RELEASE")}
	g.active.Store(g.enabled())
	return g
}
func (g *releaseGate) enabled() bool {
	if g.id == "" {
		return true
	}
	enabled, err := g.activation()
	return enabled && err == nil
}
func (g *releaseGate) activation() (bool, error) {
	v, err := os.ReadFile(g.marker)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return string(v) == g.id, nil
}
func (g *releaseGate) wait(ctx context.Context) bool {
	for !g.active.Load() {
		if g.enabled() {
			g.active.Store(true)
			break
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return ctx.Err() == nil
}
func (g *releaseGate) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.active.Load() {
			addr, _ := netip.ParseAddrPort(r.RemoteAddr)
			if r.Method != "GET" || !addr.Addr().IsLoopback() {
				w.Header().Set("Retry-After", "10")
				fail(w, 503, "站点正在更新，请稍后再试")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func probe() error {
	c := &http.Client{Timeout: 10 * time.Second, CheckRedirect: denyRedirect}
	for _, path := range []string{"/healthz", "/", "/sw.js", "/api/v1/games", "/api/v1/events"} {
		res, err := c.Get("http://127.0.0.1:8080" + path)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || len(body) == 0 || strings.HasPrefix(path, "/api/") && !json.Valid(body) {
			return fmt.Errorf("release probe failed at %s", path)
		}
	}
	return nil
}
