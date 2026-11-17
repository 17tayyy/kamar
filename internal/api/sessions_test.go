package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

type fakeSessions struct{ turns []factory.SessionTurn }

func (f *fakeSessions) Session(ctx context.Context, t factory.SessionTurn) (factory.SessionResult, error) {
	f.turns = append(f.turns, t)
	if t.OnEvent != nil {
		t.OnEvent(agent.Event{Type: "assistant", Raw: json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"a.go"}},{"type":"text","text":"Done: a.go is fixed."}]}}`)})
	}
	return factory.SessionResult{Agent: agent.Result{SessionID: "s-1"}, Branch: "kamar/session-" + t.ID, Base: "origin/main",
		Changes: []repo.Change{{Path: "a.go", Status: "modified", Additions: 1, Patch: "@@ -1 +1 @@\n-a\n+b"}}}, nil
}

func (f *fakeSessions) PublishSession(ctx context.Context, t factory.SessionTurn, title, body string, p factory.Publisher) (github.Opened, error) {
	return github.Opened{URL: "https://github.com/acme/api/pull/7"}, nil
}

func (f *fakeSessions) DiscardSession(ctx context.Context, t factory.SessionTurn) error { return nil }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 100 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("waited in vain for %s", what)
}

func TestASessionOnKamarsServer(t *testing.T) {
	k := setup(t)
	k.pair()
	fs := &fakeSessions{}
	k.s.Sessions = fs
	code, body := k.do("POST", "/api/sessions", `{"repo":"api","text":"Fix a.go"}`)
	if code != http.StatusCreated {
		t.Fatalf("starting a session = %d %s", code, body)
	}
	var line conversationLine
	json.Unmarshal([]byte(body), &line)
	waitFor(t, "the agent's answer", func() bool {
		msgs, _ := k.s.Store.Messages(line.ID, 10)
		return len(msgs) == 2 && msgs[1].Role == store.Agent
	})
	msgs, _ := k.s.Store.Messages(line.ID, 10)
	if msgs[1].Text != "Done: a.go is fixed." || !strings.Contains(string(msgs[1].Tools), "Edit") {
		t.Errorf("the agent's answer = %+v", msgs[1])
	}
	waitFor(t, "the turn to end", func() bool { return !k.s.isBusy(line.ID) })
	if code, body := k.do("GET", "/api/sessions/"+line.ID+"/changes", ""); code != http.StatusOK || !strings.Contains(body, `"path":"a.go"`) || !strings.Contains(body, `"branch":"kamar/session-`) {
		t.Errorf("its changes = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/conversations/"+line.ID+"/messages", `{"text":"And b.go"}`); code != http.StatusAccepted {
		t.Fatalf("going on = %d %s", code, body)
	}
	waitFor(t, "the second turn", func() bool { return len(fs.turns) == 2 && !k.s.isBusy(line.ID) })
	if fs.turns[1].Resume != "s-1" || fs.turns[1].Base != "origin/main" || fs.turns[1].Text != "And b.go" {
		t.Errorf("the second turn = %+v", fs.turns[1])
	}
	if code, body := k.do("POST", "/api/sessions/"+line.ID+"/task", `{}`); code != http.StatusCreated {
		t.Errorf("into a task = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/conversations?kind=chat&limit=10", ""); code != http.StatusOK || strings.Contains(body, line.ID) {
		t.Errorf("Strange's list shows the session: %s", body)
	}
	if code, body := k.do("GET", "/api/conversations?kind=session&limit=10", ""); code != http.StatusOK || !strings.Contains(body, `"repo":"api"`) {
		t.Errorf("the sessions' list = %s", body)
	}
}

func TestASessionOnOneOfTheUsersComputers(t *testing.T) {
	k := setup(t)
	k.pair()
	code, body := k.do("POST", "/api/sessions", `{"repo":"api","text":"Look at the tests","machine":"desk"}`)
	if code != http.StatusCreated {
		t.Fatalf("starting a session = %d %s", code, body)
	}
	var line conversationLine
	json.Unmarshal([]byte(body), &line)
	if !k.s.isBusy(line.ID) {
		t.Error("a session waiting for its computer is not busy")
	}
	code, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	var claimed Claimed
	json.Unmarshal([]byte(body), &claimed)
	if code != http.StatusOK || len(claimed.Turns) != 1 || claimed.Turns[0].Text != "Look at the tests" || claimed.Turns[0].Session != line.ID {
		t.Fatalf("the computer got %d %s", code, body)
	}
	seq := itoa(claimed.Turns[0].Seq)
	k.do("POST", "/api/worker/turns/"+seq+"/events", `{"type":"assistant","message":{"content":[{"type":"text","text":"Reading."}]}}`)
	if l := k.s.liveOf(line.ID); l == nil || len(l.Parts) != 1 {
		t.Errorf("the live turn = %+v", l)
	}
	if code, body := k.do("POST", "/api/conversations/"+line.ID+"/stop", `{}`); code != http.StatusAccepted {
		t.Errorf("stopping = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/worker/turns/"+seq+"/stop", ""); !strings.Contains(body, `"stop":true`) {
		t.Errorf("the computer is not told to stop: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/worker/turns/"+seq+"/done", `{"texts":["Reading.","The tests pass."],"session_id":"s-9","branch":"kamar/session-x","base":"origin/main","state":{"files":[]}}`); code != http.StatusOK {
		t.Fatalf("done = %d %s", code, body)
	}
	msgs, _ := k.s.Store.Messages(line.ID, 10)
	if len(msgs) != 2 || msgs[1].Text != "Reading.\n\nThe tests pass." || k.s.isBusy(line.ID) {
		t.Errorf("after the turn: %+v, busy %v", msgs, k.s.isBusy(line.ID))
	}
	if c, _ := k.s.Store.GetConversation(line.ID); c.Session != "s-9" || c.Branch != "kamar/session-x" {
		t.Errorf("the session after its turn = %+v", c)
	}
}

func TestDeletingASessionRemovesItsWorktreeWhereItRuns(t *testing.T) {
	k := setup(t)
	k.pair()
	code, body := k.do("POST", "/api/sessions", `{"repo":"api","text":"Look","machine":"desk"}`)
	if code != http.StatusCreated {
		t.Fatalf("starting a session = %d %s", code, body)
	}
	var line conversationLine
	json.Unmarshal([]byte(body), &line)
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	var claimed Claimed
	json.Unmarshal([]byte(body), &claimed)
	k.do("POST", "/api/worker/turns/"+itoa(claimed.Turns[0].Seq)+"/done", `{"texts":["Done."]}`)
	if code, body := k.do("POST", "/api/conversations/"+line.ID+"/arrange", `{"delete":true}`); code != http.StatusOK {
		t.Fatalf("deleting = %d %s", code, body)
	}
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	claimed = Claimed{}
	json.Unmarshal([]byte(body), &claimed)
	if len(claimed.Turns) != 1 || claimed.Turns[0].Action != "discard" || claimed.Turns[0].Source == "" || claimed.Turns[0].Session != line.ID {
		t.Fatalf("the computer is not told to remove the worktree: %s", body)
	}
	if code, body := k.do("POST", "/api/worker/turns/"+itoa(claimed.Turns[0].Seq)+"/done", `{"discarded":true}`); code != http.StatusOK {
		t.Errorf("done = %d %s", code, body)
	}
	if msgs, _ := k.s.Store.Messages(line.ID, 10); len(msgs) != 0 {
		t.Errorf("a deleted session got messages: %+v", msgs)
	}
}
