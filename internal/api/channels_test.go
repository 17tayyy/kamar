package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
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
	dir := t.TempDir()
	logf := filepath.Join(dir, "shown.log")
	notifier := filepath.Join(dir, "notifier")
	if err := os.WriteFile(notifier, []byte("#!/bin/sh\nprintf '%s|%s\\n' \"$1\" \"$2\" >> "+logf+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	shown := func() []string {
		b, _ := os.ReadFile(logf)
		os.Remove(logf)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	k.s.lookForNews(ctx)

	k.s.Config.Update(func(c *config.Config) error { c.Address = "https://kamar.example.org"; return nil })
	settings := `{"notify":{"webhook":{"url":"` + srv.URL + `","secret":"s3cret"},"desktop":{"on":true,"command":"` + notifier + `"}}}`
	if code, body := k.do("POST", "/api/settings", settings); code != 200 {
		t.Fatalf("turning the channels on: %d %s", code, body)
	}

	task := finish(t, k.s.Store, "Fix the login", store.Failed, false)
	k.s.lookForNews(ctx)
	k.s.lookForNews(ctx)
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
		h["title"] != "Did not work out · api" || h["body"] != "Fix the login" || h["url"] != "https://kamar.example.org/tasks/"+task.ID {
		t.Errorf("the webhook got %s", got[0].body)
	}
	if s := shown(); len(s) != 2 || s[0] != "Did not work out · api|Fix the login" || s[1] != "https://kamar.example.org/tasks/"+task.ID {
		t.Errorf("the system showed %q", s)
	}

	pr := finish(t, k.s.Store, "Add a cache", store.Done, true)
	if err := k.s.Store.SetPR(pr.ID, 7, "https://github.com/o/api/pull/7"); err != nil {
		t.Fatal(err)
	}
	k.s.lookForNews(ctx)
	got = calls()
	if len(got) != 1 || !strings.Contains(string(got[0].body), `"pull_request":"https://github.com/o/api/pull/7"`) {
		t.Fatalf("a pull request reached the webhook as %v", got)
	}
	shown()

	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":["tasks"],"webhook":{"url":"`+srv.URL+`"},"desktop":{"on":false}}}`); code != 200 {
		t.Fatalf("turning tasks and the system off: %d %s", code, body)
	}
	finish(t, k.s.Store, "Quietly", store.Failed, false)
	k.s.Store.Propose(store.Proposal{Why: "Speed", Items: []store.Item{{Kind: store.ItemTask, Task: "Speed it up"}}})
	k.s.lookForNews(ctx)
	got = calls()
	if len(got) != 1 || !strings.Contains(string(got[0].body), `"group":"proposals"`) || got[0].sig != "" {
		t.Fatalf("with tasks off, the webhook got %v", got)
	}
	if _, err := os.Stat(logf); err == nil {
		t.Errorf("the system showed a notice with its channel off: %q", shown())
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
	k.s.Store.Finish(task.ID, store.Waiting, json.RawMessage(`{"question":"Redis or memory?"}`), "")
	k.s.lookForNews(context.Background())
	got := calls()
	if len(got) != 1 || !strings.Contains(string(got[0].body), `"question":"Redis or memory?"`) || strings.Contains(string(got[0].body), `"url"`) {
		t.Fatalf("the webhook got %v", got)
	}
}

func TestWorkersHearTheSystemNotification(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.lookForNews(context.Background())
	if code, body := k.do("POST", "/api/settings", `{"notify":{"desktop":{"on":true,"command":"true"}}}`); code != 200 {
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
	if !strings.Contains(string(data), `"title":"Did not work out · api"`) || !strings.Contains(string(data), task.ID) {
		t.Errorf("the workers heard %s", data)
	}
}
