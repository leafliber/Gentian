package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func emailChallenge(t *testing.T, a *App, uid, email string) *http.Cookie {
	t.Helper()
	raw := token()
	id := digest(raw)
	storageExec(t, a.db, "INSERT INTO challenges VALUES(?,'email',?,?,?,?,0)", id, uid, email, a.codeMAC(id, "123456"), now()+300)
	return &http.Cookie{Name: "gt_challenge", Value: raw}
}

type checkedAuthBody struct {
	io.Reader
	check func()
}

func (b checkedAuthBody) Read(p []byte) (int, error) {
	b.check()
	return b.Reader.Read(p)
}

type checkedAuthResponse struct {
	*httptest.ResponseRecorder
	check func()
}

func (w checkedAuthResponse) Write(p []byte) (int, error) {
	w.check()
	return w.ResponseRecorder.Write(p)
}
func (w checkedAuthResponse) WriteHeader(status int) {
	w.check()
	w.ResponseRecorder.WriteHeader(status)
}

func TestAuthLockExcludesHTTP(t *testing.T) {
	a := testApp(t)
	for _, tc := range []struct {
		action, body string
		want         int
	}{
		{"email", `{"code":"123456"}`, 200},
		{"passkeys/register", "{}", 400},
		{"passkeys/login", "{}", 401},
	} {
		t.Run(tc.action, func(t *testing.T) {
			var c *http.Cookie
			if tc.action == "email" {
				c = emailChallenge(t, a, "", "test@example.org")
			} else {
				opts := call(a, "POST", "auth/"+tc.action+"/options", "{}", "")
				if opts.Code != 200 {
					t.Fatal(opts.Code, opts.Body.String())
				}
				c = opts.Result().Cookies()[0]
			}
			check := func() {
				if !a.authMu.TryLock() {
					t.Fatal("HTTP I/O inside auth critical section")
				}
				a.authMu.Unlock()
				if a.db.Stats().InUse != 0 {
					t.Fatal("HTTP I/O while holding the database connection")
				}
			}
			read := false
			body := checkedAuthBody{strings.NewReader(tc.body), func() { check(); read = true }}
			r := httptest.NewRequest("POST", "/api/v1/auth/"+tc.action+"/verify", body)
			r.Header.Set("Origin", a.origin)
			r.Header.Set("X-Gentian", "1")
			r.AddCookie(c)
			w := checkedAuthResponse{httptest.NewRecorder(), check}
			a.handler().ServeHTTP(w, r)
			if !read || w.Code != tc.want || sqlCount(t, a, "challenges WHERE id=?", digest(c.Value)) != 0 {
				t.Fatalf("read=%v code=%d body=%s", read, w.Code, w.Body.String())
			}
		})
	}
}

func TestConcurrentEmailVerification(t *testing.T) {
	a := testApp(t)
	challenge := emailChallenge(t, a, "", "test@example.org")
	start := make(chan struct{})
	result := make(chan int, 2)
	for range 2 {
		go func() {
			<-start
			result <- call(a, "POST", "auth/email/verify", `{"code":"123456"}`, "", challenge).Code
		}()
	}
	close(start)
	first, second := <-result, <-result
	if min(first, second) != 200 || max(first, second) != 400 || sqlCount(t, a, "sessions") != 1 || sqlCount(t, a, "accounts") != 1 {
		t.Fatal("same challenge accepted twice or lost", first, second)
	}
	challenge = emailChallenge(t, a, "", "test@example.org")
	for range 5 {
		if w := call(a, "POST", "auth/email/verify", `{"code":"000000"}`, "", challenge); w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
	if w := call(a, "POST", "auth/email/verify", `{"code":"123456"}`, "", challenge); w.Code != 400 {
		t.Fatal("attempt limit lost")
	}
	storageExec(t, a.db, "UPDATE limits SET count=90")
	if w := call(a, "POST", "auth/email/verify", "{}", "", challenge); w.Code != 429 {
		t.Fatal("missing verification rate limit", w.Code)
	}
}

func TestAccountWritesRecheckSession(t *testing.T) {
	a := testApp(t)
	for _, tc := range []struct{ path, body string }{
		{"push", testSubscription(t, "https://fcm.googleapis.com/device")},
		{"email/verify", `{"code":"123456"}`},
	} {
		c := testPlayer(t, a, tc.path, Prefs{})
		storageExec(t, a.db, "UPDATE accounts SET email=NULL WHERE id=?", tc.path)
		revoked := false
		r := httptest.NewRequest("POST", "/api/v1/me/"+tc.path, checkedAuthBody{strings.NewReader(tc.body), func() {
			if !revoked {
				revoked = true
				storageExec(t, a.db, "DELETE FROM sessions WHERE uid=?", tc.path)
			}
		}})
		r.Header.Set("Origin", a.origin)
		r.Header.Set("X-Gentian", "1")
		r.AddCookie(c)
		r.AddCookie(emailChallenge(t, a, tc.path, "new@example.org"))
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if !revoked || w.Code != 401 || sqlCount(t, a, "devices") != 0 || sqlCount(t, a, "accounts WHERE email IS NOT NULL") != 0 {
			t.Fatal("binding after logout", tc.path, w.Code)
		}
	}
}

// Exercise the real WebAuthn parsers and validators with a local ES256
// credential, no browser, external authenticator or pre-recorded sessions.
func TestPasskeyRegistrationAndLogin(t *testing.T) {
	a := testApp(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cbor := func(v any) []byte {
		b, err := webauthncbor.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	enc := base64.RawURLEncoding.EncodeToString
	id := random(32)
	rp := sha256.Sum256([]byte("localhost"))
	flags := protocol.FlagUserPresent | protocol.FlagUserVerified
	var user string
	var session *http.Cookie
	for _, action := range []string{"register", "login"} {
		root := "auth/passkeys/" + action
		opts := call(a, "POST", root+"/options", "{}", "")
		var options struct {
			PublicKey struct {
				Challenge string
				User      struct{ ID string }
			}
		}
		if opts.Code != 200 || json.Unmarshal(opts.Body.Bytes(), &options) != nil {
			t.Fatal(opts.Code, opts.Body.String())
		}
		challenge := opts.Result().Cookies()[0]
		client := func(kind string) []byte {
			return []byte(pack(map[string]string{"type": kind, "challenge": options.PublicKey.Challenge, "origin": a.origin}))
		}
		var response map[string]string
		if action == "register" {
			user = options.PublicKey.User.ID
			// RP hash, flags, counter, AAGUID, credential ID and COSE key.
			data := append(rp[:], byte(flags|protocol.FlagAttestedCredentialData))
			data = append(data, make([]byte, 4+16)...)
			data = append(data, 0, byte(len(id)))
			data = append(data, id...)
			data = append(data, cbor(map[int]any{1: 2, 3: -7, -1: 1, -2: key.X.FillBytes(make([]byte, 32)), -3: key.Y.FillBytes(make([]byte, 32))})...)
			att := cbor(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data})
			response = map[string]string{"clientDataJSON": enc(client("webauthn.create")), "attestationObject": enc(att)}
		} else {
			data := append(rp[:], byte(flags), 0, 0, 0, 1)
			clientData := client("webauthn.get")
			hash := sha256.Sum256(clientData)
			signedData := sha256.Sum256(append(data, hash[:]...))
			sig, err := ecdsa.SignASN1(rand.Reader, key, signedData[:])
			if err != nil {
				t.Fatal(err)
			}
			response = map[string]string{"clientDataJSON": enc(clientData), "authenticatorData": enc(data), "signature": enc(sig), "userHandle": user}
		}
		body := pack(map[string]any{"type": "public-key", "id": enc(id), "rawId": enc(id), "response": response})
		w := call(a, "POST", root+"/verify", body, "", challenge)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body.String())
		}
		session = w.Result().Cookies()[0]
		if session.Name != "gt_session" || session.MaxAge != 30*86400 {
			t.Fatal("missing session")
		}
		if call(a, "POST", root+"/verify", body, "", challenge).Code != 400 {
			t.Fatal("challenge reused")
		}
		if action == "register" {
			enablePush(t, a, session, "test-device")
			if call(a, "POST", "auth/logout", "", "", session).Code != 200 {
				t.Fatal("logout failed")
			}
		}
	}
	if sqlCount(t, a, "accounts") != 1 || sqlCount(t, a, "passkeys") != 1 || sqlCount(t, a, "sessions") != 1 || sqlCount(t, a, "devices") != 0 {
		t.Fatal("unexpected account state after sign-in")
	}
	// Binding an email is a credential change, not a new login.
	uid, err := base64.RawURLEncoding.DecodeString(user)
	if err != nil {
		t.Fatal(err)
	}
	c := emailChallenge(t, a, string(uid), "backup@example.org")
	if w := call(a, "POST", "me/email/verify", `{"code":"123456"}`, "", session, c); w.Code != 200 || sqlCount(t, a, "sessions") != 1 {
		t.Fatal("email binding failed", w.Code)
	}
	if w := call(a, "DELETE", "me/passkeys/"+hex.EncodeToString(id), "", "", session); w.Code != 200 || sqlCount(t, a, "passkeys") != 0 {
		t.Fatal("passkey removal failed", w.Code)
	}
	if w := call(a, "DELETE", "me/email", "", "", session); w.Code != 409 || sqlCount(t, a, "accounts WHERE email='backup@example.org'") != 1 {
		t.Fatal("last credential was removed", w.Code)
	}
}
