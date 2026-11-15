package api

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/store"
)

// A device's keys, from the example of RFC 8291.
const (
	devicePub  = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	devicePriv = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"
	deviceAuth = "BTBZMqHH6r4Tts7J_aSIgg"
)

// pushService is a push service that reads what it carries as the device would, and can refuse it.
type pushService struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	got    []notice
	status int
}

func newPushService(t *testing.T) *pushService {
	p := &pushService{t: t, status: http.StatusCreated}
	raw, _ := base64.RawURLEncoding.DecodeString(devicePriv)
	priv, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	auth, _ := base64.RawURLEncoding.DecodeString(deviceAuth)
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.status != http.StatusCreated {
			w.WriteHeader(p.status)
			return
		}
		var n notice
		if err := json.Unmarshal(open(t, body, priv, auth), &n); err != nil {
			t.Error(err)
		}
		p.got = append(p.got, n)
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// open decrypts a message as a device does.
func open(t *testing.T, body []byte, priv *ecdh.PrivateKey, auth []byte) []byte {
	t.Helper()
	salt, idlen := body[:16], int(body[20])
	key := body[21 : 21+idlen]
	sender, err := ecdh.P256().NewPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := priv.ECDH(sender)
	mac := hmac.New(sha256.New, auth)
	mac.Write(shared)
	ikm, _ := hkdf.Expand(sha256.New, mac.Sum(nil), "WebPush: info\x00"+string(priv.PublicKey().Bytes())+string(key), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	return plain[:len(plain)-1]
}

// take returns what reached the device since the last time.
func (p *pushService) take() []notice {
	p.mu.Lock()
	defer p.mu.Unlock()
	got := p.got
	p.got = nil
	return got
}

func finish(t *testing.T, st *store.Store, text string, state store.State, wantsPR bool) store.Task {
	t.Helper()
	task, err := st.Add(store.Task{Source: "/code/api", Text: text, WantsPR: wantsPR})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.Finish(task.ID, state, nil, ""); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestNotifyingTheUser(t *testing.T) {
	k := setup(t)
	k.pair()
	ctx := context.Background()
	if code, body := k.do("GET", "/api/push", ""); code != 200 || !strings.Contains(body, `"ready":false`) {
		t.Fatalf("without keys: %d %s", code, body)
	}
	keys, err := push.LoadKeys(filepath.Join(t.TempDir(), "push.key"))
	if err != nil {
		t.Fatal(err)
	}
	ps := newPushService(t)
	k.s.PushKeys, k.s.PushClient = keys, ps.srv.Client()
	k.s.lookForNews(ctx)

	code, body := k.do("GET", "/api/push", "")
	if code != 200 || !strings.Contains(body, `"key":"`+keys.Public()+`"`) || !strings.Contains(body, `"subscriptions":[]`) {
		t.Fatalf("push state: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/push/test", "{}"); code != 409 {
		t.Errorf("a test before subscribing: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/push/subscribe", `{"endpoint":"http://push.example/x","keys":{"p256dh":"a","auth":"b"}}`); code != 400 {
		t.Errorf("a subscription without TLS: %d %s", code, body)
	}
	sub := `{"endpoint":"` + ps.srv.URL + `/d1","keys":{"p256dh":"` + devicePub + `","auth":"` + deviceAuth + `"},"lang":"es-ES"}`
	if code, body := k.do("POST", "/api/push/subscribe", sub); code != 201 {
		t.Fatalf("subscribing: %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/devices", ""); !strings.Contains(body, `"notified":true`) {
		t.Errorf("devices: %s", body)
	}
	if code, body := k.do("POST", "/api/push/test", "{}"); code != 200 || !strings.Contains(body, `"sent":1`) {
		t.Fatalf("a test: %d %s", code, body)
	}
	if got := ps.take(); len(got) != 1 || got[0].Title != "Kamar te avisará aquí" || got[0].URL != "/settings" {
		t.Fatalf("the test reached the device as %+v", got)
	}

	finish(t, k.s.Store, "Fix the login\n\nMore words.", store.Failed, false)
	k.s.lookForNews(ctx)
	k.s.lookForNews(ctx)
	got := ps.take()
	if len(got) != 1 || got[0].Title != "No ha salido · api" || got[0].Body != "Fix the login" || got[0].Kind != "tasks" {
		t.Fatalf("a failed task reached the device as %+v", got)
	}

	task := finish(t, k.s.Store, "Add a cache", store.Done, true)
	k.s.lookForNews(ctx)
	if got := ps.take(); len(got) != 0 {
		t.Fatalf("told before its pull request opened: %+v", got)
	}
	if err := k.s.Store.SetPR(task.ID, 7, "https://github.com/o/api/pull/7"); err != nil {
		t.Fatal(err)
	}
	k.s.lookForNews(ctx)
	if got := ps.take(); len(got) != 1 || got[0].Title != "PR listo · api" || got[0].URL != "/pulls/o/api/7" {
		t.Fatalf("a pull request reached the device as %+v", got)
	}

	if code, body := k.do("POST", "/api/presence", `{"visible":true}`); code != 200 {
		t.Fatalf("presence: %d %s", code, body)
	}
	heard := make(chan []Event)
	go func() {
		heard <- k.listenAt("/api/events?lang=en", func(e Event) bool { return e.Type == "notify" })
	}()
	time.Sleep(200 * time.Millisecond)
	conv, err := k.s.Store.AddConversation(store.Conversation{Kind: store.Chat, Title: "Caching"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.Store.Propose(store.Proposal{Conversation: conv.ID, Why: "The **cache** is slow",
		Items: []store.Item{{Kind: store.ItemTask, Task: "Speed it up"}, {Kind: store.ItemTask, Task: "Measure it"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.Store.Say(conv.ID, store.Strange, "I propose two tasks."); err != nil {
		t.Fatal(err)
	}
	k.s.lookForNews(ctx)
	events := <-heard
	last := events[len(events)-1]
	data, _ := json.Marshal(last.Data)
	if !strings.Contains(string(data), `"title":"Strange proposes 2 tasks"`) || !strings.Contains(string(data), `"body":"The cache is slow"`) ||
		!strings.Contains(string(data), `"looking":true`) || !strings.Contains(string(data), `"url":"/strange/`+conv.ID+`"`) {
		t.Errorf("the app heard %s", data)
	}
	if got := ps.take(); len(got) != 0 {
		t.Fatalf("the phone buzzed while the user looked at kamar: %+v", got)
	}
	k.do("POST", "/api/presence", `{"visible":false}`)

	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":["tasks"],"contact":"mailto:me@example.org"}}`); code != 200 ||
		!strings.Contains(body, `"off":["tasks"]`) {
		t.Fatalf("turning tasks off: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":["everything"]}}`); code != 400 {
		t.Errorf("a kind that is not one: %d %s", code, body)
	}
	finish(t, k.s.Store, "Quietly", store.NeedsHuman, false)
	digest, _ := k.s.Store.AddConversation(store.Conversation{Kind: store.Digest, Digest: "morning", Title: "Morning"})
	k.s.Store.Say(digest.ID, store.Strange, "## Today\n\n**Two** pull requests [merged](https://x).")
	k.s.lookForNews(ctx)
	got = ps.take()
	if len(got) != 1 || got[0].Title != "Resumen · Morning" || got[0].Body != "Today Two pull requests merged." {
		t.Fatalf("with tasks off, the device got %+v", got)
	}

	ps.mu.Lock()
	ps.status = http.StatusGone
	ps.mu.Unlock()
	k.s.Store.Say(conv.ID, store.Strange, "Anything else?")
	k.s.lookForNews(ctx)
	if subs, _ := k.s.Store.Subscriptions(""); len(subs) != 0 {
		t.Errorf("a subscription the push service no longer has is kept: %+v", subs)
	}
}
