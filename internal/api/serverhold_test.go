package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheUsersComputersTakeTasksWhileTheServerIsHeld(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	if err := k.s.Store.HoldServer("kamar waits for 1 task to end to update itself to bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "x", Machine: "desk"})
	code, body := k.do("POST", "/api/chats", `{"where":"server"}`)
	if code != http.StatusConflict || !strings.Contains(body, "starts no conversation now") {
		t.Errorf("a conversation on the held server = %d %s", code, body)
	}
	_, body = k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token string }
	json.Unmarshal([]byte(body), &got)
	k.token = got.Token
	if _, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, task.ID) {
		t.Fatalf("the computer, while the server is held, got %s", body)
	}
}

func TestWhatTheServerDoesItselfIsCounted(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Work = &busy.Work{}
	in := make(chan struct{})
	out := make(chan struct{})
	h := k.s.doing(busy.Merge, func(http.ResponseWriter, *http.Request) {
		close(in)
		<-out
	})
	finished := make(chan struct{})
	go func() {
		h(nil, nil)
		close(finished)
	}()
	<-in
	if got := k.s.Work.Now(); got[busy.Merge] != 1 {
		t.Errorf("while it merges: %v", got)
	}
	close(out)
	<-finished
	if got := k.s.Work.Now(); len(got) != 0 {
		t.Errorf("once it merged: %v", got)
	}
}

func TestAConversationOnTheHeldServerTakesNoNewTurn(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.newChat(`{"where":"server","text":"hi"}`)
	k.waitChat(c.ID, "the first turn", turns(1))
	if err := k.s.Store.HoldServer("kamar waits for 1 task to end to update itself to bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	code, body := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"one more"}`)
	if code != http.StatusConflict || !strings.Contains(body, "takes no new message") || !strings.Contains(body, "update itself") {
		t.Errorf("a new turn on the held server = %d %s", code, body)
	}
	if strings.Contains(chattest.Read(t, dir, "stdin"), "one more") {
		t.Error("the message reached the conversation's Claude Code")
	}
	k.s.Store.HoldServer("")
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"one more"}`); code != http.StatusAccepted {
		t.Errorf("once the server goes on = %d %s", code, body)
	}
}
