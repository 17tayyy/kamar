package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestStrangeInATerminal(t *testing.T) {
	k := setup(t)
	k.pair()
	code, body := k.do("POST", "/api/strange/terminal", `{}`)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	var term struct {
		Conversation string `json:"conversation"`
		System       string `json:"system"`
	}
	json.Unmarshal([]byte(body), &term)
	if term.Conversation == "" || !strings.Contains(term.System, "in a terminal of their computer") {
		t.Fatalf("the session: %s", body)
	}
	if code, body := k.do("POST", "/api/strange/terminal", `{"project":"nope"}`); code != http.StatusBadRequest {
		t.Errorf("a project kamar lacks: %d %s", code, body)
	}

	mcp := "/api/strange/terminal/" + term.Conversation + "/mcp"
	if code, body := k.do("POST", mcp, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`); code != http.StatusOK || !strings.Contains(body, `"protocolVersion"`) {
		t.Errorf("initialize: %d %s", code, body)
	}
	if code, body := k.do("POST", mcp, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted || body != "" {
		t.Errorf("a notification: %d %q", code, body)
	}
	if code, body := k.do("POST", mcp, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); !strings.Contains(body, `"propose"`) || !strings.Contains(body, `"answer_task"`) || strings.Contains(body, `"add_task"`) {
		t.Errorf("Strange's tools: %d %s", code, body)
	}
	changed := make(chan struct{}, 1)
	go func() {
		k.listen(func(e Event) bool { return e.Type == "changed" })
		changed <- struct{}{}
	}()
	_, body = k.do("POST", mcp, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"propose","arguments":{"why":"the user asked","items":[{"kind":"task","repo":"api","task":"Fix the login"}]}}}`)
	if !strings.Contains(body, "in kamar's app") || strings.Contains(body, `"isError":true`) {
		t.Fatalf("propose: %s", body)
	}
	<-changed
	_, body = k.do("GET", "/api/proposals", "")
	if !strings.Contains(body, term.Conversation) || !strings.Contains(body, "Fix the login") {
		t.Errorf("the proposal does not wait in the app: %s", body)
	}
	_, body = k.do("GET", "/api/strange/terminal/"+term.Conversation+"/news?since=0", "")
	var news struct {
		Context string `json:"context"`
	}
	json.Unmarshal([]byte(body), &news)
	if !strings.Contains(news.Context, "still waits for the user") || !strings.Contains(news.Context, "<kamar>") {
		t.Errorf("news: %s", body)
	}

	chat, err := k.s.Strange.Start("", "")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := k.do("POST", "/api/strange/terminal/"+chat.ID+"/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); code != http.StatusNotFound {
		t.Errorf("a chat of the app's took a terminal's messages: %d", code)
	}
	k.token = ""
	if code, _ := k.do("POST", mcp, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); code != http.StatusUnauthorized {
		t.Errorf("unpaired: %d", code)
	}
}

func TestKamarTakesTheUsersTimeZone(t *testing.T) {
	k := setup(t)
	k.pair()
	k.do("GET", "/api/me", "", "X-Kamar-Zone", "Mars/Olympus")
	if z := k.s.Config.Get().Strange.Zone; z != "" {
		t.Errorf("a zone that does not exist was kept: %q", z)
	}
	k.do("GET", "/api/me", "", "X-Kamar-Zone", "Europe/Madrid")
	k.do("GET", "/api/me", "", "X-Kamar-Zone", "America/Lima")
	if z := k.s.Config.Get().Strange.Zone; z != "Europe/Madrid" {
		t.Errorf("zone: %q", z)
	}
}

func TestAComputerGetsWhatTheBrainSaysForItsTask(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.NotesFor = func(_ context.Context, task store.Task) string { return "BRAIN for " + task.Text }
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "x", Machine: "desk"})
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token string }
	json.Unmarshal([]byte(body), &got)
	k.token = got.Token
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	if !strings.Contains(body, task.ID) || !strings.Contains(body, `"notes":"BRAIN for x"`) || !strings.Contains(body, `"learn":true`) {
		t.Errorf("the computer got %s", body)
	}
}

func TestTheUserTurnsLearningOff(t *testing.T) {
	k := setup(t)
	k.pair()
	if _, body := k.do("GET", "/api/settings", ""); !strings.Contains(body, `"learn":true`) {
		t.Errorf("learning should be on by default: %s", body)
	}
	if code, body := k.do("POST", "/api/settings", `{"learn":false}`); code != 200 || !strings.Contains(body, `"learn":false`) || k.s.Config.Get().Learns() {
		t.Errorf("off: %d %s", code, body)
	}
	k.do("POST", "/api/settings", `{"learn":true}`)
	if c := k.s.Config.Get(); c.Learn != nil || !c.Learns() {
		t.Errorf("on again: %+v", c.Learn)
	}
}
