package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// Feature-level tests run the same final checks and delivery synchronously.
func deliverNow(_ target, _ string, send func()) { send() }

func addTestDevice(t *testing.T, a *App, uid, id, body string) {
	t.Helper()
	session := digest(token())
	storageExec(t, a.db, "INSERT INTO sessions VALUES(?,?,?,?)", session, uid, now()+3600, now())
	storageExec(t, a.db, "INSERT INTO devices(id,uid,body,session,created) VALUES(?,?,?,?,?)", id, uid, body, session, now())
}

func testSubscription(t *testing.T, endpoint string) string {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pack(map[string]any{"endpoint": endpoint, "keys": map[string]string{
		"auth":   base64.RawURLEncoding.EncodeToString(random(16)),
		"p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
	}})
}

func enablePush(t *testing.T, a *App, c *http.Cookie, path string) {
	t.Helper()
	w := call(a, "POST", "me/push", testSubscription(t, "https://fcm.googleapis.com/"+path), "", c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestDeviceSessionMigration(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	storageExec(t, db, "PRAGMA foreign_keys=ON")
	for _, step := range migrations[:10] {
		storageExec(t, db, step)
	}
	storageExec(t, db, `PRAGMA user_version=10;
        INSERT INTO accounts(id) VALUES('user'),('other');
        INSERT INTO sessions VALUES('live','user',unixepoch()+600,1),('expired','user',unixepoch(),1),('foreign','other',unixepoch()+600,1);
        INSERT INTO devices VALUES
          ('old','user','replaced','live',1),('keep','user','encrypted','live',2),
          ('lost','user','dummy','unknown',3),('wrong','user','dummy','foreign',3),
          ('empty','user','dummy',NULL,3),('stale','user','dummy','expired',3);`)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = upgradeSchema(tx, migrations); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	a := &App{db: db}
	if sqlCount(t, a, "devices") != 1 || sqlCount(t, a, "active_devices WHERE id='keep' AND body='encrypted' AND uid='user' AND session='live'") != 1 {
		t.Fatal("migration did not preserve just the current registration")
	}
	storageExec(t, db, "DELETE FROM sessions WHERE id='live'")
	if sqlCount(t, a, "devices") != 0 {
		t.Fatal("orphan left after session deletion")
	}
}

func TestDeviceSessionExpiryAndLogout(t *testing.T) {
	a := testApp(t)
	one := testPlayer(t, a, "u", Prefs{})
	two := &http.Cookie{Name: "gt_session", Value: token()}
	storageExec(t, a.db, "INSERT INTO sessions VALUES(?,'u',?,?)", digest(two.Value), now()+600, now())
	enablePush(t, a, one, "one")
	enablePush(t, a, two, "two")
	all, err := targets(a.db)
	if err != nil || len(all) != 2 {
		t.Fatal(len(all), err)
	}
	storageExec(t, a.db, "UPDATE sessions SET expires=unixepoch() WHERE id=?", digest(two.Value))
	me := call(a, "GET", "me", "", "", one)
	if me.Code != 200 || !strings.Contains(me.Body.String(), `"push":true`) || !strings.Contains(me.Body.String(), `"otherPush":false`) {
		t.Fatal("expired device still appears in channel settings")
	}
	active, err := targets(a.db)
	if err != nil || len(active) != 1 || active[0].id != digest("https://fcm.googleapis.com/one") {
		t.Fatal("recipient selection included expired device", err)
	}
	a.pushClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatal("delivered a stale registration")
		return nil, nil
	})
	for _, dest := range all {
		if dest.id != active[0].id {
			a.deliver(t.Context(), dest, "stale", notification{})
		}
	}
	if sqlCount(t, a, "deliveries") != 0 {
		t.Fatal("stale job consumed an attempt")
	}
	a.pruneExpired()
	if sqlCount(t, a, "devices") != 1 || sqlCount(t, a, "sessions") != 1 {
		t.Fatal("wrong session sweep")
	}
	if w := call(a, "POST", "auth/logout", "", "", one); w.Code != 200 {
		t.Fatal(w.Code)
	}
	a.deliver(t.Context(), active[0], "logged-out", notification{})
	if sqlCount(t, a, "devices") != 0 || sqlCount(t, a, "deliveries") != 0 {
		t.Fatal("logout left a live device")
	}
}

func TestPushProvidersAndLimit(t *testing.T) {
	t.Setenv("WEB_PUSH_EXTRA_HOSTS", "notify.example.org")
	a := testApp(t)
	c := testPlayer(t, a, "u", Prefs{})
	for _, host := range []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com", "wns2-db5p.notify.windows.com", "notify.example.org"} {
		enable := call(a, "POST", "me/push", testSubscription(t, "https://"+host+"/abc"), "", c)
		if enable.Code != 200 {
			t.Errorf("valid host %s: %d", host, enable.Code)
		}
	}
	for _, endpoint := range []string{"https://other.example.com/a", "https://notify.example.org.evil.test/a", "https://badpush.apple.com/a", "https://fcm.googleapis.com:443/a", "https://example@fcm.googleapis.com/a", "https://127.0.0.1/a", "http://fcm.googleapis.com/a", "https://fcm.googleapis.com/a#frag"} {
		if w := call(a, "POST", "me/push", testSubscription(t, endpoint), "", c); w.Code != 400 {
			t.Errorf("accepted %s: %d", endpoint, w.Code)
		}
	}
	if sqlCount(t, a, "devices") != 1 {
		t.Fatal("multiple devices per session")
	}
	for i := 1; i < maxPushDevices; i++ {
		addTestDevice(t, a, "u", fmt.Sprint(i), "dummy")
	}
	enablePush(t, a, c, "replacement")
	other := &http.Cookie{Name: "gt_session", Value: token()}
	storageExec(t, a.db, "INSERT INTO sessions VALUES(?,'u',?,?)", digest(other.Value), now()+600, now())
	if w := call(a, "POST", "me/push", testSubscription(t, "https://fcm.googleapis.com/extra"), "", other); w.Code != 409 {
		t.Fatal("device limit not enforced", w.Code)
	}
	if w := call(a, "DELETE", "me/push", "", "", c); w.Code != 200 {
		t.Fatal(w.Code)
	}
	enablePush(t, a, other, "extra")
	if sqlCount(t, a, "devices") != maxPushDevices {
		t.Fatal("unexpected number of devices")
	}
}

func TestPushPolicyAtDelivery(t *testing.T) {
	a := testApp(t)
	if a.pushClient == a.client || a.pushClient.Timeout <= 0 || a.pushClient.Timeout > 8*time.Second || a.client.Timeout != 100*time.Second {
		t.Fatal("push and model deadlines must be independent")
	}
	c := testPlayer(t, a, "user", Prefs{})
	enablePush(t, a, c, "ok")
	all, err := targets(a.db)
	if err != nil || len(all) != 1 {
		t.Fatal(err)
	}
	dest := all[0]
	calls := 0
	a.pushClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "fcm.googleapis.com" {
			t.Fatalf("untrusted request %s", r.URL.Host)
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 8*time.Second {
			t.Fatal("push attempt has no short deadline")
		}
		switch calls {
		case 1:
			return reply(503, ""), nil
		case 2:
			return reply(201, ""), nil
		case 3:
			enablePush(t, a, c, "ok")
			return reply(410, ""), nil
		case 4:
			redirect := reply(307, "")
			redirect.Header = http.Header{"Location": {"https://untrusted.example.org/push"}}
			return redirect, nil
		default:
			return reply(404, ""), nil
		}
	})
	a.deliver(t.Context(), dest, "first", notification{})
	a.deliver(t.Context(), dest, "second", notification{})
	if calls != 1 || sqlCount(t, a, "devices WHERE failures=1 AND retry>unixepoch()") != 1 || sqlCount(t, a, "deliveries") != 1 {
		t.Fatal("no device backoff")
	}
	storageExec(t, a.db, "UPDATE devices SET retry=0")
	a.deliver(t.Context(), dest, "second", notification{})
	if calls != 2 || sqlCount(t, a, "devices WHERE failures=0") != 1 || sqlCount(t, a, "deliveries WHERE done=1") != 1 {
		t.Fatal("no recovery")
	}
	a.deliver(t.Context(), dest, "third", notification{})
	all, err = targets(a.db)
	if err != nil || len(all) != 1 || all[0].data == dest.data {
		t.Fatal("late 410 removed new subscription")
	}
	a.deliver(t.Context(), dest, "old-registration", notification{})
	if calls != 3 || sqlCount(t, a, "deliveries WHERE id='old-registration'") != 0 {
		t.Fatal("queued job for replaced device was claimed")
	}
	a.deliver(t.Context(), all[0], "fourth", notification{})
	if calls != 4 || sqlCount(t, a, "devices WHERE failures=1") != 1 {
		t.Fatal("push redirect did not stop at the trusted host")
	}
	storageExec(t, a.db, "UPDATE devices SET retry=0")
	a.deliver(t.Context(), all[0], "fifth", notification{})
	if calls != 5 || sqlCount(t, a, "devices") != 0 {
		t.Fatal("expired endpoint not removed")
	}
	addTestDevice(t, a, "user", "legacy", a.seal(testSubscription(t, "https://untrusted.example.org/push")))
	all, err = targets(a.db)
	if err != nil || len(all) != 1 {
		t.Fatal(err)
	}
	a.deliver(t.Context(), all[0], "old-provider", notification{})
	if calls != 5 {
		t.Fatal("legacy address escaped provider check")
	}
}

func TestDeliveryIsolationAcrossSweeps(t *testing.T) {
	a := testApp(t)
	cfg := sampleSMTP()
	a.smtp.Store(&cfg)
	d := notice()
	ev := runNotice(t, a, d)
	prefs := Prefs{Overrides: map[string]bool{ev.ID: true}}
	slow := testPlayer(t, a, "slow", prefs)
	enablePush(t, a, slow, "slow")
	d.Text = strings.Replace(d.Text, "04/10", "04/11", 1)
	runNotice(t, a, d)
	started := make(chan struct{}, 2)
	fast := make(chan struct{}, 1)
	mail := make(chan struct{}, 1)
	a.pushClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/slow" {
			started <- struct{}{}
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		fast <- struct{}{}
		return reply(201, ""), nil
	})
	a.mail = func(_ context.Context, _ smtpConfig, to string, _ mailMessage) error {
		if to != "normal@example.org" {
			t.Errorf("unexpected mail to %s", to)
		}
		mail <- struct{}{}
		return nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	ticks := make(chan time.Time, 1)
	stopped := make(chan struct{})
	go func() { defer close(stopped); a.runDeliveries(ctx, ticks) }()
	defer func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(3 * time.Second):
			t.Error("workers did not stop on cancellation")
		}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("initial push not started")
	}
	// New work, including cleanup, arrives while the original push is blocked.
	prefs.Email = true
	normal := testPlayer(t, a, "normal", prefs)
	enablePush(t, a, normal, "normal")
	storageExec(t, a.db, "INSERT INTO sessions VALUES('expired','normal',0,0)")
	d.Text = strings.Replace(d.Text, "04/11", "04/12", 1)
	runNotice(t, a, d)
	ticks <- time.Now()
	deadline := time.After(3 * time.Second)
	fastDone, mailDone := fast, mail
	for fastDone != nil || mailDone != nil {
		select {
		case <-started:
			t.Fatal("same account occupied two push workers")
		case <-fastDone:
			fastDone = nil
		case <-mailDone:
			mailDone = nil
		case <-deadline:
			t.Fatal("slow push blocked the next sweep, another user's push or email")
		}
	}
	if sqlCount(t, a, "sessions WHERE id='expired'") != 0 {
		t.Fatal("cleanup did not run")
	}
}

func TestDeliveryQueueFairness(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	q := startDeliveryQueue(ctx, &wg, 1)
	defer func() { cancel(); wg.Wait() }()
	started := make(chan struct{})
	release := make(chan struct{})
	results := make(chan string, 4)
	q.add("a", "a1", func() {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	<-started
	q.add("a", "a1", func() { results <- "duplicate" })
	q.add("a", "a2", func() { results <- "a2" })
	q.add("b", "b1", func() { results <- "b1" })
	close(release)
	for _, want := range []string{"b1", "a2"} {
		select {
		case got := <-results:
			if got != want {
				t.Fatalf("want %s got %s", want, got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("queue stalled")
		}
	}
}
