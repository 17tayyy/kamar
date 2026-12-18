package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/store"
)

// approvesNotes stands for claude as the reviewer of the notes: it approves every change it is given.
const approvesNotes = `#!/bin/sh
cat > /dev/null
echo '{"type":"result","subtype":"success","is_error":false,"session_id":"r","result":"judged","structured_output":{"verdicts":[` +
	`{"n":1,"keep":true,"why":"it is what they said"},{"n":2,"keep":true,"why":"it is what they said"}]}}'
`

func TestWhatTheUserPrefersAndDecidesIsKeptWithoutAskingThem(t *testing.T) {
	k, _ := decisionsKit(t)
	ctx := t.Context()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte(approvesNotes), 0o755); err != nil {
		t.Fatal(err)
	}
	k.s.Strange.Runner = agent.Runner{Binary: bin}
	keys, err := push.LoadKeys(filepath.Join(t.TempDir(), "push.key"))
	if err != nil {
		t.Fatal(err)
	}
	ps := newPushService(t)
	k.s.PushKeys, k.s.PushClient = keys, ps.srv.Client()
	k.s.lookForNews(ctx)
	if code, body := k.do("POST", "/api/push/subscribe", `{"endpoint":"`+ps.srv.URL+`/d1","keys":{"p256dh":"`+devicePub+`","auth":"`+deviceAuth+`"},"lang":"en"}`); code != 201 {
		t.Fatalf("subscribing: %d %s", code, body)
	}
	waits := k.s.waitingCount(ctx)

	// Nobody is told of the preference a task learned while it waits for the reviewer, nor of what they decided.
	task, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add a cache"})
	if err != nil {
		t.Fatal(err)
	}
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Cancelled, json.RawMessage(`{"Learned":[{"name":"no-tables","description":"Answers carry no tables",`+
		`"kind":"preference","everywhere":true,"body":"The user wants prose, never a table."}]}`), "")
	k.s.lookForNews(ctx)
	ps.take()
	k.s.Strange.Learned(ctx, task.ID)
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[1].ID, `{"option":1,"note":"It reads better."}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Proposal == "" {
		t.Fatalf("deciding = %d %s", code, body)
	}
	quiet := func(when string) {
		t.Helper()
		k.s.lookForNews(ctx)
		if got := ps.take(); len(got) != 0 {
			t.Errorf("%s the user was told: %+v", when, got)
		}
		if _, body := k.do("GET", "/api/proposals", ""); strings.TrimSpace(body) != "[]" {
			t.Errorf("%s the Inbox has %s", when, body)
		}
		if n := k.s.waitingCount(ctx); n > waits {
			t.Errorf("%s the daily summary counts %d things that wait, not %d", when, n, waits)
		}
		status, err := k.s.Tools.Call(ctx, "status", json.RawMessage(`{"whole":true}`))
		if err != nil || strings.Contains(string(mustJSON(t, status)), "proposals_waiting") {
			t.Errorf("%s status says the brain waits for the user: %s, %v", when, mustJSON(t, status), err)
		}
	}
	if ps, _ := k.s.Store.Proposals("", true, 10); len(ps) != 2 {
		t.Fatalf("what waits for the reviewer = %+v", ps)
	}
	quiet("before the reviewer")

	run, stop := context.WithCancel(ctx)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		k.s.Strange.KeepReviewed(run, 0, 10*time.Millisecond)
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if ps, _ := k.s.Store.Proposals("", true, 10); len(ps) == 0 {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the reviewer left %+v", ps)
		}
	}
	stop()
	<-ended
	quiet("after the reviewer")

	var h struct {
		Changes []changeView `json:"changes"`
	}
	code, body = k.do("GET", "/api/wong/changes", "")
	if code != http.StatusOK || json.Unmarshal([]byte(body), &h) != nil {
		t.Fatalf("the history = %d %s", code, body)
	}
	undone := 0
	for _, c := range h.Changes {
		if c.Machine != "reviewer" {
			continue
		}
		t.Logf("in the history: %s %s by %s", c.Action, c.Path, c.Machine)
		if !c.Latest || c.Action != "created" {
			t.Errorf("the history has %+v, which cannot be undone", c)
		}
		if code, body := k.do("POST", "/api/wong/changes/"+strconv.FormatInt(c.Seq, 10)+"/undo", "{}"); code != http.StatusOK {
			t.Errorf("undoing %s = %d %s", c.Path, code, body)
		}
		if _, err := k.s.Store.BrainFile(c.Path); err == nil {
			t.Errorf("%s is still in the brain once undone", c.Path)
		}
		t.Logf("undone from the history: %s", c.Path)
		undone++
	}
	if undone != 2 {
		t.Errorf("the reviewer kept %d notes, not the preference and the decision: %s", undone, body)
	}
}
