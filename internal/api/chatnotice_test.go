package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

func TestATaskAConversationFollowsWakesItsAgent(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.slow(dir)
	other := k.slow(dir)
	if err := k.s.Store.SetChatSession(c.ID, "sess-follows", ""); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetChatSession(other.ID, "sess-other", ""); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.Follow("sess-follows", store.FollowTask, "t1"); err != nil {
		t.Fatal(err)
	}
	h := happening{Kind: hPull, Task: "t1", Repo: "app", Subject: "Fix the login", Pull: "https://github.com/o/app/pull/7"}
	k.s.wakeChats(context.Background(), h)
	k.s.wakeChats(context.Background(), happening{Kind: hProposal, Task: "t1"})

	got := k.viewOf(c.ID).queued()
	for _, want := range []string{`<kamar-notice task="t1" kind="pull">`, "Task t1 of app ended with a pull request: Fix the login", "https://github.com/o/app/pull/7", "AskUserQuestion"} {
		if !strings.Contains(got, want) {
			t.Errorf("the conversation that follows t1 heard %q, without %q", got, want)
		}
	}
	if strings.Count(got, noticeTag) != 1 {
		t.Errorf("it heard %d notices, want only the task's: %q", strings.Count(got, noticeTag), got)
	}
	if q := k.viewOf(other.ID).queued(); q != "" {
		t.Errorf("a conversation that does not follow t1 heard %q", q)
	}
}

func TestTheBridgeOfAConversationGetsItsInstructions(t *testing.T) {
	k := setup(t)
	k.pair()
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"claude-code","version":"2"}}}`
	_, out := k.do("POST", "/api/mcp", init, mcp.ChatHeader, "1")
	if !strings.Contains(out, "never start kamar watch") || strings.Contains(out, "start kamar watch with the Monitor tool") {
		t.Errorf("a conversation of the app, through the bridge, is told: %s", out)
	}
	if _, out := k.do("POST", "/api/mcp", init); !strings.Contains(out, "start kamar watch with the Monitor tool") {
		t.Errorf("a session of Claude Code is no longer told to watch: %s", out)
	}
}

func TestAConversationFollowsATaskFromItsCard(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.slow(dir)
	// Each line of its Claude Code names its session: the last one before it waits must be in before the test takes it off.
	chattest.Eventually(t, "the first fragment", func() bool {
		k.s.drafts.mu.Lock()
		defer k.s.drafts.mu.Unlock()
		d := k.s.drafts.of[c.ID]
		return d != nil && len(d.Parts) == 1
	})
	task, err := k.s.Store.Add(store.Task{Source: "app", Text: "Fix the login"})
	if err != nil {
		t.Fatal(err)
	}
	// Its turn says its session once: cleared before that, it would come back.
	chattest.Eventually(t, "its session", func() bool { return k.chatState(c.ID).Session != "" })
	if err := k.s.Store.SetChatSession(c.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/follow", `{"task":"`+task.ID+`","follow":true}`); code != http.StatusConflict {
		t.Errorf("following before the conversation has a session = %d %s", code, out)
	}
	if err := k.s.Store.SetChatSession(c.ID, "sess-card", ""); err != nil {
		t.Fatal(err)
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/follow", `{"task":"`+task.ID+`","follow":true}`); code != http.StatusOK || !strings.Contains(out, task.ID) {
		t.Fatalf("following = %d %s", code, out)
	}
	k.s.wakeChats(context.Background(), happening{Kind: hDone, Task: task.ID, Repo: "app", Subject: "Fix the login"})
	if q := k.viewOf(c.ID).queued(); !strings.Contains(q, `<kamar-notice task="`+task.ID+`"`) {
		t.Errorf("the conversation that follows the task from its card heard %q", q)
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/follow", `{"task":"`+task.ID+`","follow":false}`); code != http.StatusOK || strings.Contains(out, task.ID) {
		t.Errorf("unfollowing = %d %s", code, out)
	}
	if code, out := k.do("GET", "/api/chats/"+c.ID+"/follows", ""); code != http.StatusOK || out != `{"tasks":[]}`+"\n" && out != `{"tasks":[]}` {
		t.Errorf("what it follows after = %d %q", code, out)
	}
	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/follow", `{"task":"nope","follow":true}`); code != http.StatusNotFound {
		t.Errorf("following a task kamar does not have = %d", code)
	}
}
