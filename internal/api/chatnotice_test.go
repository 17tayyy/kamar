package api

import (
	"context"
	"strings"
	"testing"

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
