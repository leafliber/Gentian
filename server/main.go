package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"io"
	"io/fs"
	"log"
	"modernc.org/sqlite"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed all:static
var assets embed.FS

var cn = time.FixedZone("UTC+8", 8*3600)

type App struct {
	db *sql.DB
	storage
	access              accessPolicy
	origin, admin       string
	artMu               sync.RWMutex
	artIndex            map[artKey]artFile
	key                 []byte
	wa                  *webauthn.WebAuthn
	client, media       *http.Client
	pushClient          *http.Client
	extraPushHosts      []string
	smtp                atomic.Pointer[smtpConfig]
	mail                func(context.Context, smtpConfig, string, mailMessage) error
	vapidPriv, vapidPub string
	wake, parse         chan struct{}
	syncGame            chan string
	codeWake            map[string]chan bool
	codeRunning         sync.Map
	artJobs             sync.Map
	artDecode           sync.Mutex
	configMu            sync.Mutex
	authMu              sync.Mutex
	// Claims and service backoff are shared. Never hold this across network I/O.
	parserMu         sync.Mutex
	activeDocs       []string
	cooldownRevision int
	cooldownUntil    int64
	failures         int
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func token() string { return base64.RawURLEncoding.EncodeToString(random(32)) }
func random(n int) []byte {
	v := make([]byte, n)
	if _, e := rand.Read(v); e != nil {
		panic(e)
	}
	return v
}
func digest(v string) string { s := sha256.Sum256([]byte(v)); return hex.EncodeToString(s[:]) }
func pack(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return string(b)
}
func now() int64 { return time.Now().Unix() }
func notify(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}
func (a *App) cipher() cipher.AEAD {
	block, err := aes.NewCipher(a.key)
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return g
}
func (a *App) seal(s string) string {
	return base64.StdEncoding.EncodeToString(a.cipher().Seal(nil, nil, []byte(s), nil))
}
func (a *App) unseal(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	plain, err := a.cipher().Open(nil, nil, b, nil)
	return string(plain), err
}
func openApp(dir, origin string) (*App, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !(u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")) {
		return nil, errors.New("PUBLIC_URL must be an HTTPS origin or HTTP localhost, without a path")
	}
	access, err := readAccess()
	if err != nil {
		return nil, err
	}
	paths, err := prepareStorage(dir)
	if err != nil {
		return nil, err
	}
	a := &App{storage: paths, access: access, origin: origin, wake: make(chan struct{}, 1), parse: make(chan struct{}, 1), mail: sendSMTP}
	a.syncGame = make(chan string, len(games))
	a.codeWake = map[string]chan bool{}
	for _, g := range games {
		a.codeWake[rewardKey(g.ID)] = make(chan bool, 1)
	}
	for _, game := range codeGames {
		a.codeWake[game] = make(chan bool, 1)
	}
	a.admin = os.Getenv("ADMIN_TOKEN")
	if a.admin == "" {
		if a.admin, err = a.secret(adminFile, token); err != nil {
			return nil, err
		}
	}
	if len(a.admin) < 24 {
		return nil, errors.New("ADMIN_TOKEN too short, use at least 24 random characters")
	}
	master, err := a.secret(masterFile, token)
	if err != nil {
		return nil, err
	}
	if a.key, err = base64.RawURLEncoding.DecodeString(master); err != nil || len(a.key) != 32 {
		return nil, errors.New("invalid master key")
	}
	a.wa, err = webauthn.New(&webauthn.Config{RPDisplayName: "Gentian", RPID: u.Hostname(), RPOrigins: []string{origin}, AuthenticatorSelection: protocol.AuthenticatorSelection{
		ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(), UserVerification: protocol.VerificationRequired,
	}})
	if err != nil {
		return nil, err
	}
	if err = a.initVAPID(); err != nil {
		return nil, err
	}
	a.client = &http.Client{Transport: safeTransport(), CheckRedirect: denyRedirect, Timeout: 100 * time.Second}
	a.pushClient = &http.Client{Transport: safeTransport(), CheckRedirect: denyRedirect, Timeout: 8 * time.Second}
	for _, host := range strings.Split(os.Getenv("WEB_PUSH_EXTRA_HOSTS"), ",") {
		if h := strings.ToLower(strings.TrimSpace(host)); h != "" {
			a.extraPushHosts = append(a.extraPushHosts, h)
		}
	}
	a.media = &http.Client{Transport: safeTransport(), CheckRedirect: denyRedirect, Timeout: 20 * time.Second}
	if err = a.openStorage(); err != nil {
		return nil, err
	}
	return a, nil
}

func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Println("response interrupted")
	}
}
func fail(w http.ResponseWriter, status int, msg string) { http.Error(w, msg, status) }
func internal(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	var dbError *sqlite.Error
	if errors.As(err, &dbError) {
		log.Printf("internal failure (SQLite code %d)", dbError.Code())
	} else {
		log.Printf("internal failure (%T)", err)
	}
	fail(w, 500, "暂时无法完成操作")
	return true
}
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "请求格式错误")
		return false
	}
	return true
}
func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if !internal(w, a.db.Ping()) {
			respond(w, map[string]bool{"ok": true})
		}
	})
	mux.HandleFunc("GET /api/v1/games", a.listGames)
	mux.HandleFunc("GET /api/v1/games/{game}/art/{slot}", a.serveArt)
	mux.HandleFunc("GET /api/v1/events", a.listEvents)
	mux.HandleFunc("GET /api/v1/changes", a.recentChanges)
	mux.HandleFunc("GET /api/v1/events/{id}", a.detail)
	mux.HandleFunc("GET /api/v1/admin/status", a.status)
	a.managementRoutes(mux)
	mux.HandleFunc("PUT /api/v1/admin/config", a.saveConfig)
	mux.HandleFunc("POST /api/v1/admin/test", a.testAI)
	mux.HandleFunc("GET /api/v1/admin/smtp", a.getSMTP)
	mux.HandleFunc("GET /api/v1/admin/smtp/preview", a.previewMail)
	mux.HandleFunc("PUT /api/v1/admin/smtp", a.saveSMTP)
	mux.HandleFunc("POST /api/v1/admin/smtp/test", a.testSMTP)
	mux.HandleFunc("POST /api/v1/admin/sync", func(w http.ResponseWriter, r *http.Request) { notify(a.wake); respond(w, true) })
	a.authRoutes(mux)
	a.subscriptionRoutes(mux)
	a.taskRoutes(mux)
	a.assistantRoutes(mux)
	a.codeRoutes(mux)
	mux.HandleFunc("GET /api/", http.NotFound)
	root, _ := fs.Sub(assets, "static")
	files := http.FileServerFS(root)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/admin", "/admin/", "/", "/calendar", "/codes", "/games", "/subscriptions",
			"/subscriptions/tasks", "/subscriptions/ai", "/subscriptions/confirm", "/skills/gentian", "/oauth/authorize", "/subscriptions/new", "/subscriptions/calendar", "/subscriptions/login":
			r.URL.Path = "/"
		}
		if strings.HasPrefix(r.URL.Path, "/admin/") {
			r.URL.Path = "/"
		}
		if strings.Contains(r.URL.Path, "/.") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https://*.mihoyo.com https://*.hoyoverse.com https://aki-gm-resources-back.aki-game.com https://static.gametalk.qq.com https://web.hycdn.cn; style-src 'self' 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'")
		h.Set("Cache-Control", "no-store")
		if adminPath(r.URL.Path) && !a.access.allowAdmin(r) {
			http.NotFound(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			remote := r.URL.Path == "/mcp" || r.URL.Path == "/oauth/register" || r.URL.Path == "/oauth/token" || r.URL.Path == "/oauth/revoke"
			if remote {
				if origin := r.Header.Get("Origin"); origin != "" && origin != a.origin {
					fail(w, 403, "Invalid origin")
					return
				}
			} else if r.Header.Get("Origin") != a.origin || r.Header.Get("X-Gentian") != "1" {
				fail(w, 403, "请从本站操作，检查 PUBLIC_URL")
				return
			}
			limit := int64(128 << 10)
			if r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/api/v1/admin/games/") && strings.Contains(r.URL.Path, "/art/") {
				limit = uploadLimit
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			if strings.HasPrefix(r.URL.Path, "/api/v1/me/") {
				a.accountAction(w, r, mux)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
			retry, err := a.verifyAdminToken(r)
			if retry > 0 {
				w.Header().Set("Retry-After", fmt.Sprint(retry))
			}
			if authFailed(w, err) {
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func main() {
	dir := env("DATA_DIR", "data")
	if len(os.Args) > 2 {
		log.Fatal("usage: gentian [admin-token|health|init|snapshot|restore|probe|activate|activation|version]")
	}
	command := ""
	if len(os.Args) == 2 {
		command = os.Args[1]
	}
	switch command {
	case "admin-token":
		if os.Getenv("ADMIN_TOKEN") != "" {
			fmt.Println("使用部署环境中指定的 ADMIN_TOKEN")
			return
		}
		data, err := readAdminToken(dir)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(string(data))
		return
	case "version":
		fmt.Printf("%s schema=%d\n", buildVersion, len(migrations))
		return
	case "snapshot":
		if st, e := os.Stdout.Stat(); e != nil || st.Mode()&os.ModeCharDevice != 0 {
			log.Fatal("snapshot requires output redirection")
		}
		if err := snapshot(dir, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	case "restore":
		if err := restoreSnapshot(dir, os.Stdin); err != nil {
			log.Fatal(err)
		}
		return
	case "probe":
		if err := probe(); err != nil {
			log.Fatal(err)
		}
		return
	case "activation":
		gate := newGate(dir)
		if gate.id == "" {
			log.Fatal("not a managed release")
		}
		active, err := gate.activation()
		if err != nil {
			log.Fatal(err)
		}
		if active {
			fmt.Println("active")
		} else {
			fmt.Println("waiting")
		}
		return
	case "activate":
		gate := newGate(dir)
		if gate.id == "" {
			log.Fatal("not a managed release")
		}
		if err := writePrivate(gate.marker, []byte(gate.id), 0); err != nil {
			log.Fatal(err)
		}
		return
	case "health":
		client := &http.Client{Timeout: 4 * time.Second}
		res, e := client.Get("http://127.0.0.1:8080/healthz")
		if e != nil || res.StatusCode != 200 {
			os.Exit(1)
		}
		res.Body.Close()
		return
	case "", "init":
	default:
		log.Fatal("usage: gentian [admin-token|health|init|snapshot|restore|probe|activate|activation|version]")
	}
	a, err := openApp(dir, strings.TrimRight(env("PUBLIC_URL", "http://localhost:8080"), "/"))
	if err != nil {
		log.Fatal(err)
	}
	defer a.db.Close()
	if command == "init" {
		if err := a.verifyStorage(); err != nil {
			log.Fatal(err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(a.storageStatus()); err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	gate := newGate(dir)
	var workers sync.WaitGroup
	workers.Go(func() {
		if !gate.wait(ctx) {
			return
		}
		workers.Go(func() { a.syncLoop(ctx) })
		for _, game := range codeGames {
			workers.Go(func() { a.codeLoop(ctx, game) })
		}
		for _, g := range games {
			workers.Go(func() { a.rewardLoop(ctx, g.ID) })
		}
		workers.Go(func() { a.artLoop(ctx) })
		// A long gallery must not stall other games or newly edited notices.
		for range 3 {
			workers.Go(func() { a.parseLoop(ctx) })
		}
		workers.Go(func() { a.reviewLoop(ctx) })
		workers.Go(func() { a.cycleLoop(ctx) })
		workers.Go(func() { a.deliverLoop(ctx) })
	})
	server := &http.Server{Addr: env("LISTEN_ADDR", ":8080"), Handler: gate.wrap(a.handler()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		log.Printf("Gentian %s · admin at /admin", a.origin)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Print(err)
			stop()
		}
	}()
	<-ctx.Done()
	timeout, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server.Shutdown(timeout)
	workers.Wait()
}
