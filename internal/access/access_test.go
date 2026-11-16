package access

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// team is an Access team: it serves its public keys, and signs tokens as Access does.
type team struct {
	srv     *httptest.Server
	keys    map[string]*rsa.PrivateKey
	fetches atomic.Int32
}

func newTeam(t *testing.T) *team {
	tm := &team{keys: map[string]*rsa.PrivateKey{}}
	tm.add(t, "k1")
	tm.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cdn-cgi/access/certs" {
			http.NotFound(w, r)
			return
		}
		tm.fetches.Add(1)
		var set struct {
			Keys []map[string]string `json:"keys"`
		}
		for kid, k := range tm.keys {
			set.Keys = append(set.Keys, map[string]string{"kid": kid, "kty": "RSA", "alg": "RS256",
				"n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes())})
		}
		json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(tm.srv.Close)
	return tm
}

func (tm *team) add(t *testing.T, kid string) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tm.keys[kid] = k
}

func (tm *team) domain() string { return strings.TrimPrefix(tm.srv.URL, "https://") }

func (tm *team) sign(kid string, header, claims map[string]any) string {
	if header == nil {
		header = map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"}
	}
	h, _ := json.Marshal(header)
	c, _ := json.Marshal(claims)
	unsigned := b64(h) + "." + b64(c)
	sum := sha256.Sum256([]byte(unsigned))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, tm.keys[kid], crypto.SHA256, sum[:])
	return unsigned + "." + b64(sig)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func TestOnlyWhatAccessLetThroughReachesKamar(t *testing.T) {
	tm := newTeam(t)
	now := time.Unix(1_800_000_000, 0)
	v := &Verifier{Team: tm.domain(), AUD: "aud-kamar", Client: tm.srv.Client(), Now: func() time.Time { return now }}
	kamar := v.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("kamar")) }))
	good := map[string]any{"aud": []string{"aud-kamar"}, "iss": tm.srv.URL, "exp": now.Add(time.Hour).Unix(), "nbf": now.Add(-time.Minute).Unix(),
		"email": "someone@example.com"}
	with := func(change func(map[string]any)) map[string]any {
		c := map[string]any{}
		for k, v := range good {
			c[k] = v
		}
		change(c)
		return c
	}
	ask := func(tok string, cookie bool) (int, string) {
		r := httptest.NewRequest("GET", "/api/status", nil)
		if cookie {
			r.AddCookie(&http.Cookie{Name: "CF_Authorization", Value: tok})
		} else if tok != "" {
			r.Header.Set(Header, tok)
		}
		w := httptest.NewRecorder()
		kamar.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	if code, body := ask(tm.sign("k1", nil, good), false); code != 200 || body != "kamar" {
		t.Fatalf("a good token: %d %s", code, body)
	}
	if code, _ := ask(tm.sign("k1", nil, with(func(c map[string]any) { c["aud"] = "aud-kamar" })), true); code != 200 {
		t.Errorf("a good token in Access's cookie, with one audience: %d", code)
	}
	tampered := strings.Split(tm.sign("k1", nil, good), ".")
	evil, _ := json.Marshal(with(func(c map[string]any) { c["email"] = "evil@example.com" }))
	tampered[1] = b64(evil)

	for why, tok := range map[string]string{
		"no token":         "",
		"garbage":          "a.b",
		"another audience": tm.sign("k1", nil, with(func(c map[string]any) { c["aud"] = []string{"aud-other"} })),
		"another team":     tm.sign("k1", nil, with(func(c map[string]any) { c["iss"] = "https://evil.cloudflareaccess.com" })),
		"expired":          tm.sign("k1", nil, with(func(c map[string]any) { c["exp"] = now.Add(-2 * time.Minute).Unix() })),
		"not yet valid":    tm.sign("k1", nil, with(func(c map[string]any) { c["nbf"] = now.Add(5 * time.Minute).Unix() })),
		"no expiry":        tm.sign("k1", nil, with(func(c map[string]any) { delete(c, "exp") })),
		"unsigned":         tm.sign("k1", map[string]any{"alg": "none", "kid": "k1"}, good),
		"tampered":         strings.Join(tampered, "."),
		"unknown key":      func() string { tm.add(t, "k9"); s := tm.sign("k9", nil, good); delete(tm.keys, "k9"); return s }(),
	} {
		if code, body := ask(tok, false); code != 403 || !strings.Contains(body, "only through Cloudflare Access") {
			t.Errorf("%s: %d %s", why, code, body)
		}
	}

	v.Emails = []string{"Someone@Example.com"}
	if code, _ := ask(tm.sign("k1", nil, good), false); code != 200 {
		t.Errorf("the one person let in: %d", code)
	}
	if code, body := ask(tm.sign("k1", nil, with(func(c map[string]any) { c["email"] = "other@example.com" })), false); code != 403 ||
		!strings.Contains(body, "someone else's") {
		t.Errorf("someone Access let in by a policy too wide: %d %s", code, body)
	}
	service := with(func(c map[string]any) { delete(c, "email"); c["common_name"] = "client.access" })
	if code, _ := ask(tm.sign("k1", nil, service), false); code != 403 {
		t.Errorf("a service token not named: %d", code)
	}
	v.Services = []string{"client.access"}
	if code, _ := ask(tm.sign("k1", nil, service), false); code != 200 {
		t.Errorf("the user's computer, by its service token: %d", code)
	}
	v.Emails, v.Services = nil, nil

	fetched := tm.fetches.Load()
	tm.add(t, "k2")
	rotated := tm.sign("k2", nil, good)
	if code, _ := ask(rotated, false); code != 403 || tm.fetches.Load() != fetched {
		t.Errorf("an unknown key fetched the keys again within a minute: %d, %d fetches", code, tm.fetches.Load())
	}
	now = now.Add(2 * time.Minute)
	good["exp"] = now.Add(time.Hour).Unix()
	if code, body := ask(tm.sign("k2", nil, good), false); code != 200 {
		t.Errorf("after Cloudflare rotated its keys: %d %s", code, body)
	}
}

func TestKamarKnowsWhomAccessLetIn(t *testing.T) {
	tm := newTeam(t)
	now := time.Unix(1_800_000_000, 0)
	v := &Verifier{Team: tm.domain(), AUD: "aud-kamar", Client: tm.srv.Client(), Now: func() time.Time { return now },
		Emails: []string{"me@example.com"}, Services: []string{"client.access"}}
	var got Identity
	var known bool
	kamar := v.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, known = From(r.Context()) }))
	ask := func(claims map[string]any) {
		got, known = Identity{}, false
		claims["aud"], claims["iss"], claims["exp"] = "aud-kamar", tm.srv.URL, now.Add(time.Hour).Unix()
		r := httptest.NewRequest("GET", "/api/me", nil)
		r.Header.Set(Header, tm.sign("k1", nil, claims))
		kamar.ServeHTTP(httptest.NewRecorder(), r)
	}
	ask(map[string]any{"email": "me@example.com"})
	if !known || !got.Person() || got.Email != "me@example.com" {
		t.Errorf("the user: %+v %v", got, known)
	}
	ask(map[string]any{"common_name": "client.access"})
	if !known || got.Person() || got.Service != "client.access" {
		t.Errorf("the user's computer: %+v %v", got, known)
	}
	ask(map[string]any{"email": "stranger@example.com", "common_name": "client.access"})
	if got.Person() {
		t.Errorf("a service token that names someone not let in passed for a person: %+v", got)
	}
}
