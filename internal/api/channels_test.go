package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
)

type hookCall struct {
	body []byte
	sig  string
}

func newHookReceiver(t *testing.T) (*httptest.Server, func() []hookCall) {
	var mu sync.Mutex
	var calls []hookCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, hookCall{b, r.Header.Get("X-Kamar-Signature")})
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return srv, func() []hookCall {
		mu.Lock()
		defer mu.Unlock()
		out := calls
		calls = nil
		return out
	}
}

func TestNotifyingOnChannels(t *testing.T) {
	k := setup(t)
	k.pair()
	ctx := context.Background()
	srv, calls := newHookReceiver(t)
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	shown := func() []desktopNotice {
		var out []desktopNotice
		for {
			select {
			case e := <-events:
				if d, ok := e.Data.(desktopNotice); ok && e.Type == "desktop" {
					out = append(out, d)
				}
			default:
				return out
			}
		}
	}
	look := func() {
		k.s.lookForNews(ctx)
		k.s.news.out.Wait()
	}
	look()

	k.s.Config.Update(func(c *config.Config) error { c.Address = "https://kamar.example.org"; return nil })
	settings := `{"notify":{"webhook":{"url":"` + srv.URL + `","secret":"s3cret"},"desktop":{"on":true,"command":"my-notifier --quiet"}}}`
	if code, body := k.do("POST", "/api/settings", settings); code != 200 {
		t.Fatalf("turning the channels on: %d %s", code, body)
	}

	if code, body := k.do("GET", "/api/settings", ""); code != 200 || strings.Contains(body, "s3cret") || !strings.Contains(body, `"signed":true`) {
		t.Fatalf("the settings show the webhook's secret, or not that there is one: %s", body)
	}
	task := finish(t, k.s.Store, "Fix the login", store.Failed, false)
	look()
	look()
	got := calls()
	if len(got) != 1 {
		t.Fatalf("the webhook got %d calls, want 1", len(got))
	}
	if got[0].sig != sign("s3cret", got[0].body) || !strings.HasPrefix(got[0].sig, "sha256=") {
		t.Errorf("signature %q does not sign the body", got[0].sig)
	}
	var h map[string]any
	if err := json.Unmarshal(got[0].body, &h); err != nil {
		t.Fatal(err)
	}
	if h["kind"] != "failed" || h["group"] != "tasks" || h["repo"] != "api" || h["task"] != task.ID ||
		h["title"] != "Did not work out · api" || h["body"] != "Fix the login\nIt failed with an error: its page has it" || h["type"] != "failed" || h["url"] != "https://kamar.example.org/tasks/"+task.ID {
		t.Errorf("the webhook got %s", got[0].body)
	}
	if s := shown(); len(s) != 1 || s[0].Title != "Did not work out · api" || s[0].Body != "Fix the login\nIt failed with an error: its page has it\nhttps://kamar.example.org/tasks/"+task.ID ||
		s[0].Command != "my-notifier --quiet" || s[0].Path != "/tasks/"+task.ID {
		t.Errorf("the workers were sent %+v", s)
	}

	pr := finish(t, k.s.Store, "Add a cache", store.Done, true)
	if err := k.s.Store.SetPR(pr.ID, 7, "https://github.com/o/api/pull/7"); err != nil {
		t.Fatal(err)
	}
	look()
	if got = calls(); len(got) != 0 {
		t.Fatalf("a pull request kamar did not read yet reached the webhook as %s", got[0].body)
	}
	k.at(time.Now().Add(pullLimit + time.Minute))
	look()
	k.at(time.Now())
	got = calls()
	if len(got) != 1 || !strings.Contains(string(got[0].body), `"kind":"pull"`) || !strings.Contains(string(got[0].body), `"group":"tasks","type":"pull"`) ||
		!strings.Contains(string(got[0].body), `"pull_request":"https://github.com/o/api/pull/7"`) {
		t.Fatalf("a pull request reached the webhook as %v", got)
	}
	shown()

	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":["tasks"],"webhook":{"url":"`+srv.URL+`"},"desktop":{"on":false}}}`); code != 200 {
		t.Fatalf("turning tasks and the system off: %d %s", code, body)
	}
	finish(t, k.s.Store, "Quietly", store.Failed, false)
	k.s.Store.Propose(store.Proposal{Why: "Speed", Items: []store.Item{{Kind: store.ItemTask, Task: "Speed it up"}}})
	look()
	got = calls()
	if len(got) != 1 || !strings.Contains(string(got[0].body), `"group":"proposals"`) || got[0].sig != sign("s3cret", got[0].body) {
		t.Fatalf("with tasks off, the webhook got %v, signed with the secret it kept", got)
	}
	if s := shown(); len(s) != 0 {
		t.Errorf("the workers were sent a notice with its channel off: %+v", s)
	}
}

func TestWaitingTaskReachesTheWebhookWithItsQuestion(t *testing.T) {
	k := setup(t)
	k.pair()
	srv, calls := newHookReceiver(t)
	k.s.lookForNews(context.Background())
	if code, body := k.do("POST", "/api/settings", `{"notify":{"webhook":{"url":"`+srv.URL+`"}}}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Pick a cache"})
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Waiting, json.RawMessage(`{"Question":"Redis or memory?"}`), "")
	k.s.lookForNews(context.Background())
	k.s.news.out.Wait()
	got := calls()
	if len(got) != 1 || !strings.Contains(string(got[0].body), `"question":"Redis or memory?"`) || strings.Contains(string(got[0].body), `"url"`) {
		t.Fatalf("the webhook got %v", got)
	}
}

func TestWorkersHearTheSystemNotification(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.lookForNews(context.Background())
	if code, body := k.do("POST", "/api/settings", `{"notify":{"desktop":{"on":true}}}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	next := k.openStream("/api/events")
	task := finish(t, k.s.Store, "Fix the login", store.Failed, false)
	k.s.lookForNews(context.Background())
	events := next(func(e Event) bool { return e.Type == "desktop" })
	if len(events) == 0 || events[len(events)-1].Type != "desktop" {
		t.Fatalf("the workers heard no system notification: %+v", events)
	}
	data, _ := json.Marshal(events[len(events)-1].Data)
	if !strings.Contains(string(data), `"title":"Did not work out · api"`) || !strings.Contains(string(data), `"path":"/tasks/`+task.ID+`"`) {
		t.Errorf("the workers heard %s", data)
	}
	// One with a query of its own, and no address of kamar's to write before it.
	k.s.Store.Propose(store.Proposal{Why: "Speed", Items: []store.Item{{Kind: store.ItemTask, Task: "Speed it up"}}})
	k.s.lookForNews(context.Background())
	events = next(func(e Event) bool {
		data, _ := json.Marshal(e.Data)
		return e.Type == "desktop" && strings.Contains(string(data), `"path":"/?work=wait:proposal:`)
	})
	if len(events) == 0 || events[len(events)-1].Type != "desktop" {
		t.Errorf("the workers did not hear where a proposal is: %+v", events)
	}
}

func TestTheWebhookLinksTheSavedAddressAndHoldsNothingUp(t *testing.T) {
	k := setup(t)
	k.pair()
	release := make(chan struct{})
	var mu sync.Mutex
	var bodies []string
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		<-release
	}))
	defer slow.Close()
	defer close(release)
	if err := os.WriteFile(filepath.Join(k.s.Data, "address"), []byte("https://kamar.example.net\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k.s.lookForNews(context.Background())
	if code, body := k.do("POST", "/api/settings", `{"notify":{"webhook":{"url":"`+slow.URL+`"}}}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	task := finish(t, k.s.Store, "Fix the login", store.Failed, false)
	done := make(chan struct{})
	go func() {
		k.s.lookForNews(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a webhook that does not answer holds up the other notices")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := slices.Clone(bodies)
		mu.Unlock()
		if len(got) == 1 {
			if !strings.Contains(got[0], `"url":"https://kamar.example.net/tasks/`+task.ID+`"`) {
				t.Errorf("the webhook got %s", got[0])
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the webhook got nothing")
}

func TestTheWebhookSecretIsKeptUntilTakenAway(t *testing.T) {
	k := setup(t)
	k.pair()
	secret := func() string { return k.s.Config.Get().Notify.Webhook.Secret }
	post := func(webhook string) (int, string) {
		return k.do("POST", "/api/settings", `{"notify":{"webhook":`+webhook+`}}`)
	}
	for _, s := range []string{"set", "off"} {
		if code, body := post(`{"url":"https://hooks.example.org/k","secret":"` + s + `"}`); code != 200 || secret() != s {
			t.Fatalf("%s is a secret like any other: %d %s, secret %q", s, code, body, secret())
		}
	}
	if code, body := post(`{"url":"https://hooks.example.org/k","secret":""}`); code != 200 || secret() != "off" {
		t.Fatalf("saved with no secret: %d %s, secret %q", code, body, secret())
	}
	if code, body := post(`{"url":"https://hooks.example.org/k","secret":"","remove_secret":true}`); code != 200 || secret() != "" ||
		k.s.Config.Get().Notify.Webhook.URL != "https://hooks.example.org/k" {
		t.Fatalf("taking the secret away: %d %s, webhook %+v", code, body, k.s.Config.Get().Notify.Webhook)
	}
	post(`{"url":"https://hooks.example.org/k","secret":"s3cret"}`)
	if got, err := settings.Value(k.s.Config.Get(), "notify.webhook.secret"); err != nil || got != true {
		t.Fatalf("get_settings tells the secret as %v (%v), not whether there is one", got, err)
	}
	k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_setting","arguments":{"key":"notify.webhook.secret","value":true}}}`)
	if secret() != "s3cret" {
		t.Fatalf("writing back what get_settings read changed the secret to %q", secret())
	}
	k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"set_setting","arguments":{"key":"notify.webhook.secret","value":""}}}`)
	if secret() != "" || k.s.Config.Get().Notify.Webhook.URL != "https://hooks.example.org/k" {
		t.Errorf("set_setting with an empty secret left %+v", k.s.Config.Get().Notify.Webhook)
	}
}

func TestChannelsSpeakTheUsersLanguage(t *testing.T) {
	k := setup(t)
	k.pair()
	srv, calls := newHookReceiver(t)
	k.s.lookForNews(context.Background())
	k.s.Config.Update(func(c *config.Config) error { c.Strange.Language = "es"; return nil })
	if code, body := k.do("POST", "/api/settings", `{"notify":{"webhook":{"url":"`+srv.URL+`"}}}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	finish(t, k.s.Store, "Añade la opción", store.Failed, false)
	k.s.lookForNews(context.Background())
	k.s.news.out.Wait()
	if got := calls(); len(got) != 1 || !strings.Contains(string(got[0].body), `"title":"No ha salido · api"`) ||
		!strings.Contains(string(got[0].body), `\ntrabajo `) {
		t.Fatalf("the webhook got %v", got)
	}
}
