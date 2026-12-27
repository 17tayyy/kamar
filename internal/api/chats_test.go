package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// chats gives the kit's server a host of conversations with a claude that answers as chattest's does, and returns the
// folder that claude keeps what it was given in.
func (k *kit) chats() string {
	k.t.Helper()
	bin, dir := chattest.Claude(k.t)
	h := &chat.Host{Binary: bin, Data: k.s.Data}
	k.s.RunChats(h)
	// kamar's server stops as it does, waiting for what goes on of its conversations, such as tidying a worktree,
	// before the test's folders and store go.
	k.t.Cleanup(func() {
		k.stop()
		k.s.waitChores()
		h.CloseAll()
	})
	return dir
}

func (k *kit) newChat(body string) store.ClaudeChat {
	k.t.Helper()
	code, out := k.do("POST", "/api/chats", body)
	var c store.ClaudeChat
	if code != http.StatusCreated || json.Unmarshal([]byte(out), &c) != nil || c.ID == "" {
		k.t.Fatalf("creating a conversation = %d %s", code, out)
	}
	return c
}

func (k *kit) chatEventsOf(id string) []chat.Event {
	k.t.Helper()
	return k.eventsAt(id + "?subagents=1")
}

func (k *kit) eventsAt(path string) []chat.Event {
	k.t.Helper()
	_, out := k.do("GET", "/api/chats/"+path, "")
	var got struct {
		Chat   store.ClaudeChat
		Events []chat.Event
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		k.t.Fatalf("%v: %s", err, out)
	}
	return got.Events
}

func (k *kit) chatState(id string) store.ClaudeChat {
	k.t.Helper()
	c, err := k.s.Store.GetChat(id)
	if err != nil {
		k.t.Fatal(err)
	}
	return c
}

func (k *kit) waitChat(id, what string, ok func(store.ClaudeChat, []chat.Event) bool) []chat.Event {
	k.t.Helper()
	var evs []chat.Event
	chattest.Eventually(k.t, what, func() bool {
		// Its state first: an event is kept before the state it brings.
		c := k.chatState(id)
		evs = k.chatEventsOf(id)
		return ok(c, evs)
	})
	return evs
}

func eventKinds(evs []chat.Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Kind)
	}
	return out
}

func turns(n int) func(store.ClaudeChat, []chat.Event) bool {
	return func(c store.ClaudeChat, evs []chat.Event) bool {
		ends := 0
		for _, e := range evs {
			if e.Kind == chat.TurnEnd {
				ends++
			}
		}
		return ends == n && c.State == store.ChatIdle
	}
}

func TestAConversationOnTheServerTalksUsesToolsAndStops(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("hi"), 0o644)
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: repo})
		return nil
	})
	c := k.newChat(fmt.Sprintf(`{"where":"server","repo":%q,"model":"claude-opus-5-5","text":"LIST the files\nplease"}`, filepath.Base(repo)))
	if c.Machine != "" || c.Repo != repo || c.Permission != "auto" || c.Title != "LIST the files" || !c.Running {
		t.Errorf("the conversation = %+v", c)
	}
	evs := k.waitChat(c.ID, "the first turn", turns(1))
	if want := []string{"user", "thinking", "tool_use", "tool_result", "text", "cost", "turn_end"}; !slices.Equal(eventKinds(evs), want) {
		t.Fatalf("events = %v, want %v", eventKinds(evs), want)
	}
	if evs[2].Tool != "Bash" || !strings.Contains(evs[3].Text, "hello.txt") || evs[4].Text != "Listed." || evs[5].CostUSD != 0.25 {
		t.Errorf("events = %+v", evs)
	}
	got := k.chatState(c.ID)
	if got.Session != "s-new" || got.Model != "claude-fake-1" || got.CostUSD != 0.25 {
		t.Errorf("after the turn = %+v", got)
	}
	if pwd := strings.TrimSpace(chattest.Read(t, dir, "pwd")); pwd != repo {
		t.Errorf("ran in %s, not the repository's checkout", pwd)
	}

	if code, body := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"SLOW please"}`); code != http.StatusAccepted {
		t.Fatalf("saying = %d %s", code, body)
	}
	chattest.Eventually(t, "the turn to start", func() bool { return strings.Contains(chattest.Read(t, dir, "stdin"), "SLOW") })
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/interrupt", `{}`); code != http.StatusAccepted {
		t.Fatalf("interrupting = %d %s", code, body)
	}
	evs = k.waitChat(c.ID, "the stopped turn", turns(2))
	last := evs[len(evs)-1]
	if last.Subtype != "error_during_execution" || !slices.ContainsFunc(evs, func(e chat.Event) bool { return e.Code == chat.NoticeInterrupted }) {
		t.Errorf("the stopped turn = %+v", evs[len(evs)-4:])
	}
	// What it had written when it stopped stays, though Claude Code never sent it whole.
	if i := slices.IndexFunc(evs, func(e chat.Event) bool { return e.Code == chat.NoticeInterrupted }); i < 1 || evs[i-1].Kind != chat.Text || evs[i-1].Text != "Working" {
		t.Errorf("before the stop = %+v", evs[max(0, i-2):])
	}
	if runs := chattest.Runs(t, dir); len(runs) != 1 {
		t.Errorf("claude started %d times for one conversation", len(runs))
	}

	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/close", `{}`); code != http.StatusOK {
		t.Fatalf("closing = %d", code)
	}
	chattest.Eventually(t, "it to stop", func() bool { return !k.chatState(c.ID).Running && k.s.chatHost().Len() == 0 })
	if got := k.chatState(c.ID); got.State != store.ChatClosed {
		t.Errorf("closed = %+v", got)
	}
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"more"}`); code != http.StatusConflict || !strings.Contains(body, `"closed"`) {
		t.Errorf("saying to a closed conversation = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/chats", ""); code != http.StatusOK || !strings.Contains(body, c.ID) {
		t.Errorf("list = %d %s", code, body)
	}
}

// A conversation whose Claude Code ended just before the user's message reached it waits for the user again, and says so.
func TestAMessageThatFindsNoClaudeCodeLeavesTheConversationWaiting(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{"where":"server","text":"hi"}`)
	k.waitChat(c.ID, "the first turn", turns(1))
	k.s.chatHost().Close(c.ID)
	chattest.Eventually(t, "it to stop", func() bool { return !k.chatState(c.ID).Running })
	// The server has yet to hear it ended.
	if err := k.s.Store.SetChatRunning(c.ID, true); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"again"}`); code != http.StatusConflict || !strings.Contains(body, `"not_running"`) {
		t.Errorf("saying to one that ended = %d %s", code, body)
	}
	evs := k.chatEventsOf(c.ID)
	if got := k.chatState(c.ID); got.State != store.ChatIdle || evs[len(evs)-1].Code != chat.NoticeEnded {
		t.Errorf("it is %s after %+v, not waiting for the user with the notice that it ended", got.State, evs[len(evs)-1])
	}
	if err := k.s.Store.SetChatRunning(c.ID, false); err != nil {
		t.Fatal(err)
	}
	k.say(c.ID, "once more")
	k.waitChat(c.ID, "the turn after it", turns(2))
}

func TestPermissionsAreAnsweredThroughTheAPI(t *testing.T) {
	for _, decision := range []string{"allow", "deny"} {
		t.Run(decision, func(t *testing.T) {
			k := setup(t)
			k.pair()
			dir := k.chats()
			home := t.TempDir()
			t.Setenv("HOME", home)
			c := k.newChat(`{"where":"server","text":"ASK to make a file"}`)
			evs := k.waitChat(c.ID, "the permission", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State == store.ChatWaiting })
			p := evs[len(evs)-1]
			if p.Kind != chat.Permission || p.Request != "p-1" || p.Tool != "Bash" || p.Permission == nil {
				t.Fatalf("the permission = %+v", p)
			}
			if code, _ := k.do("POST", "/api/chats/"+c.ID+"/permissions/p-1", `{"decision":"maybe"}`); code != http.StatusBadRequest {
				t.Errorf("a decision that is none = %d", code)
			}
			code, body := k.do("POST", "/api/chats/"+c.ID+"/permissions/p-1", fmt.Sprintf(`{"decision":%q,"message":"not that"}`, decision))
			if code != http.StatusOK {
				t.Fatalf("answering = %d %s", code, body)
			}
			if code, _ := k.do("POST", "/api/chats/"+c.ID+"/permissions/p-1", `{"decision":"allow"}`); code != http.StatusConflict {
				t.Errorf("answering twice = %d", code)
			}
			evs = k.waitChat(c.ID, "the turn's end", turns(1))
			_, err := os.Stat(filepath.Join(home, "made.txt"))
			if made := err == nil; made != (decision == "allow") {
				t.Errorf("made.txt made = %v", made)
			}
			i := slices.IndexFunc(evs, func(e chat.Event) bool { return e.Kind == chat.PermissionAnswer })
			if i < 0 || evs[i].Decision != decision || evs[i].Request != "p-1" {
				t.Errorf("events = %+v", evs)
			}
			stdin := chattest.Read(t, dir, "stdin")
			if !strings.Contains(stdin, `"behavior":"`+decision+`"`) || (decision == "deny") != strings.Contains(stdin, "not that") {
				t.Errorf("claude read:\n%s", stdin)
			}
		})
	}
}

func TestTheServerRunsAsManyConversationsAsItsSlots(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	k.newChat(`{}`)
	k.newChat(`{"where":"server"}`)
	code, body := k.do("POST", "/api/chats", `{}`)
	if code != http.StatusConflict || !strings.Contains(body, `"no_room"`) || !strings.Contains(body, "chat.server_slots") {
		t.Errorf("a third conversation = %d %s", code, body)
	}
	if cs, _ := k.s.Store.Chats(10); len(cs) != 2 {
		t.Errorf("the one that found no room was kept: %d conversations", len(cs))
	}
	k.s.Config.Update(func(c *config.Config) error {
		c.Chat.ServerSlots = 3
		return nil
	})
	k.newChat(`{}`)
	if n := k.s.chatHost().Len(); n != 3 {
		t.Errorf("%d run", n)
	}
}

func TestAConversationWithNoComputerConnectedRunsOnTheServer(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	d, _, _ := k.s.Store.AddDevice("desk (worker)")
	k.s.Store.SetMachine(d.ID, "desk", 2)
	k.s.Store.DB().Exec(`UPDATE devices SET worked_at = ? WHERE id = ?`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), d.ID)
	c := k.newChat(`{}`)
	if c.Machine != "" || !c.Running {
		t.Errorf("with desk off, it runs on %q", c.Machine)
	}
	if code, body := k.do("POST", "/api/chats", `{"where":"desk"}`); code != http.StatusConflict || !strings.Contains(body, "desk is not connected") {
		t.Errorf("asked to run on desk = %d %s", code, body)
	}
	k.s.Config.Update(func(c *config.Config) error {
		c.Chat.ServerSlots = -1
		return nil
	})
	code, body := k.do("POST", "/api/chats", `{}`)
	if code != http.StatusConflict || !strings.Contains(body, "desk is not connected") || !strings.Contains(body, "runs no conversations") {
		t.Errorf("with no room anywhere = %d %s", code, body)
	}
}

func TestTheFragmentsOfAnAnswerAreNotToldToEveryApp(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{"where":"server"}`)
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	next := k.openStream("/api/chats/" + c.ID + "/events")
	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"hi"}`); code != http.StatusAccepted {
		t.Fatal(code)
	}
	got := next(func(e Event) bool {
		ev, _ := e.Data.(map[string]any)
		return e.Type == "event" && ev["kind"] == chat.TurnEnd
	})
	var deltas []string
	for _, e := range got {
		if ev, _ := e.Data.(map[string]any); e.Type == "event" && ev["kind"] == chat.Delta {
			deltas = append(deltas, ev["text"].(string))
		}
	}
	if !slices.Equal(deltas, []string{"Hel", "lo"}) {
		t.Errorf("the conversation's stream gave the fragments %v: %+v", deltas, got)
	}
	// The conversation is idle again a moment after its turn ends; what came before that is in events already.
	var global []string
	for strings.Count(strings.Join(global, " "), "changed") < 2 {
		select {
		case e := <-events:
			global = append(global, e.Type)
		case <-time.After(10 * time.Second):
			t.Fatalf("/api/events got %v, and nothing more", global)
		}
	}
	for len(events) > 0 {
		global = append(global, (<-events).Type)
	}
	// Answering and idle again: the conversation's two changes of state, and nothing for its four lines and fragments.
	if !slices.Equal(global, []string{"changed", "changed"}) {
		t.Errorf("/api/events got %v", global)
	}
}

func TestTheStreamOfAConversationStartsFromWhereTheAppWas(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{"where":"server","text":"hi"}`)
	evs := k.waitChat(c.ID, "the turn", turns(1))
	got := k.listenAt(fmt.Sprintf("/api/chats/%s/events?after=%d", c.ID, evs[1].Seq), func(e Event) bool {
		ev, _ := e.Data.(map[string]any)
		return e.Type == "event" && ev["kind"] == chat.TurnEnd
	})
	if got[0].Type != "chat" {
		t.Errorf("the stream starts with %+v", got[0])
	}
	var seqs []float64
	for _, e := range got[1:] {
		seqs = append(seqs, e.Data.(map[string]any)["seq"].(float64))
	}
	if want := []float64{3, 4}; !slices.Equal(seqs, want) {
		t.Errorf("after 2 it streamed %v", seqs)
	}
}

func TestAStreamThatStartsInTheMiddleOfAnAnswerShowsWhatWasWritten(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.newChat(`{"where":"server","text":"SLOW please"}`)
	chattest.Eventually(t, "the first fragment", func() bool {
		k.s.drafts.mu.Lock()
		defer k.s.drafts.mu.Unlock()
		d := k.s.drafts.of[c.ID]
		return d != nil && len(d.Parts) == 1
	})
	got := k.listenAt("/api/chats/"+c.ID+"/events", func(e Event) bool { return e.Type == "draft" })
	if len(got) != 3 || got[0].Type != "chat" || got[1].Data.(map[string]any)["kind"] != chat.User {
		t.Fatalf("the stream = %+v", got)
	}
	d := got[2].Data.(map[string]any)
	parts := d["parts"].([]any)
	if d["after"].(float64) != 1 || len(parts) != 1 || parts[0].(map[string]any)["text"] != "Working" || parts[0].(map[string]any)["block"] != chat.Text {
		t.Errorf("the draft = %+v", d)
	}

	// Once the kept events say more than the draft, it is not sent, nor are the fragments it held.
	if err := k.s.chatHost().Write(c.ID, agent.UserLine("go on")); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "the answer", func() bool { return strings.Contains(chattest.Read(t, dir, "stdin"), "go on") })
	k.waitChat(c.ID, "the turn", turns(1))
	got = k.listenAt("/api/chats/"+c.ID+"/events", func(e Event) bool {
		ev, _ := e.Data.(map[string]any)
		return e.Type == "event" && ev["kind"] == chat.TurnEnd
	})
	for _, e := range got {
		if ev, _ := e.Data.(map[string]any); e.Type == "draft" || ev["kind"] == chat.Delta {
			t.Errorf("after the turn the stream gave %+v", e)
		}
	}
}

func TestATurnThatFailsKeepsWhatWasWrittenAndTheListSaysItFailed(t *testing.T) {
	k := setup(t)
	k.pair()
	c, err := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	k.s.addChatEvent(c.ID, chat.Event{Kind: chat.User, Text: "hi"})
	k.s.setChatState(c.ID, store.ChatAnswering)
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	list := func() map[string]any {
		_, out := k.do("GET", "/api/chats", "")
		var got []map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 {
			t.Fatalf("list = %s", out)
		}
		return got[0]
	}

	k.s.chatLine(c.ID, []byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`))
	if got := list(); got["tool"] != "Bash" || got["failed"] != nil {
		t.Errorf("while it runs a tool, the list says %+v", got)
	}
	k.s.chatLine(c.ID, []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"a.txt"}]}}`))
	if got := list(); got["tool"] != nil {
		t.Errorf("after the tool, the list says %+v", got)
	}
	var told []string
	for len(events) > 0 {
		if e := <-events; e.Type == "chat" {
			told = append(told, e.Data.(map[string]string)["tool"])
		}
	}
	if !slices.Equal(told, []string{"Bash", ""}) {
		t.Errorf("the apps were told the tools %q", told)
	}

	k.s.chatLine(c.ID, []byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Half an ans"}}}`))
	k.s.chatLine(c.ID, []byte(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"API error","total_cost_usd":0.1}`))
	evs := k.chatEventsOf(c.ID)
	if want := []string{"user", "tool_use", "tool_result", "text", "cost", "turn_end"}; !slices.Equal(eventKinds(evs), want) {
		t.Fatalf("events = %v, want %v", eventKinds(evs), want)
	}
	if evs[3].Text != "Half an ans" {
		t.Errorf("what it had written = %q", evs[3].Text)
	}
	if got := list(); got["failed"] != true || got["state"] != "idle" {
		t.Errorf("after the error, the list says %+v", got)
	}

	k.s.addChatEvent(c.ID, chat.Event{Kind: chat.User, Text: "again"})
	k.s.chatLine(c.ID, []byte(`{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0.2}`))
	if got := list(); got["failed"] != nil {
		t.Errorf("after a turn that went well, the list says %+v", got)
	}
}

func TestTheListFollowsToolsThatRunAtOnce(t *testing.T) {
	k := setup(t)
	k.pair()
	c, err := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	k.s.addChatEvent(c.ID, chat.Event{Kind: chat.User, Text: "hi"})
	tool := func() any {
		_, out := k.do("GET", "/api/chats", "")
		var got []map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 {
			t.Fatalf("list = %s", out)
		}
		return got[0]["tool"]
	}
	use := func(id, name string) {
		k.s.chatLine(c.ID, []byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"`+id+`","name":"`+name+`","input":{}}]}}`))
	}
	result := func(id string) {
		k.s.chatLine(c.ID, []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"`+id+`","content":"ok"}]}}`))
	}
	use("t1", "Read")
	use("t2", "Bash")
	if got := tool(); got != "Bash" {
		t.Errorf("with Read and Bash open, the list says %v", got)
	}
	result("t2")
	if got := tool(); got != "Read" {
		t.Errorf("with Read still open, the list says %v", got)
	}
	use("t3", "Grep")
	result("t1")
	if got := tool(); got != "Grep" {
		t.Errorf("once Read ended and Grep runs, the list says %v", got)
	}
	k.s.chatLine(c.ID, []byte(`{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0.1}`))
	if got := tool(); got != nil {
		t.Errorf("after the turn, the list says %v", got)
	}
}

func TestAServerRestartedInTheMiddleOfATurnSaysSo(t *testing.T) {
	k := setup(t)
	k.pair()
	c, _ := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto", Session: "s-old"})
	k.s.Store.SetChatRunning(c.ID, true)
	k.s.Store.SetChatState(c.ID, store.ChatAnswering)
	k.s.settleChats()
	got := k.chatState(c.ID)
	evs := k.chatEventsOf(c.ID)
	if got.Running || got.State != store.ChatIdle || len(evs) != 1 || evs[0].Code != chat.NoticeRestarted {
		t.Errorf("after the restart: %+v %+v", got, evs)
	}
	dir := k.chats()
	k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"hi"}`)
	k.waitChat(c.ID, "the turn", turns(1))
	if runs := chattest.Runs(t, dir); len(runs) != 1 || !slices.Contains(runs[0], "s-old") {
		t.Errorf("it did not go on in its session: %v", runs)
	}
}

// worker is a computer connected to the kit's server, which it reaches with its own token.
type worker struct {
	k      *kit
	device store.Device
	token  string
	// takesFiles says it is a kamar worker that takes the files of a message, as it tells the server when it polls.
	takesFiles bool
}

func (k *kit) worker(name string, slots int) *worker {
	k.t.Helper()
	d, token, err := k.s.Store.AddDevice(name + " (worker)")
	if err != nil {
		k.t.Fatal(err)
	}
	w := &worker{k: k, device: d, token: token}
	w.claim(name, slots, nil)
	return w
}

func (w *worker) do(method, path, body string) (int, string) {
	w.k.t.Helper()
	return w.k.do(method, path, body, "Authorization", "Bearer "+w.token)
}

func (w *worker) claim(name string, slots int, running []string) string {
	w.k.t.Helper()
	r, _ := json.Marshal(running)
	if running == nil {
		r = []byte("[]")
	}
	_, body := w.do("POST", "/api/worker/claim", fmt.Sprintf(`{"machine":%q,"slots":%d,"running":%s}`, name, slots, r))
	return body
}

func (w *worker) poll(running ...string) []store.ChatCommand {
	w.k.t.Helper()
	r, _ := json.Marshal(append([]string{}, running...))
	takes := "[]"
	if w.takesFiles {
		takes = `["say"]`
	}
	code, body := w.do("POST", "/api/worker/chats/poll", fmt.Sprintf(`{"running":%s,"takes":%s}`, r, takes))
	var out struct{ Commands []store.ChatCommand }
	if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
		w.k.t.Fatalf("poll = %d %s", code, body)
	}
	return out.Commands
}

func TestAConversationRunsOnAConnectedComputerAndTakesOneOfItsSlots(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"hi","model":"m-2","permission":"manual"}`)
	if c.Machine != "desk" {
		t.Fatalf("it runs on %q, not on the computer with a free slot", c.Machine)
	}
	cmds := w.poll()
	if len(cmds) != 2 || cmds[0].Kind != "start" || cmds[1].Kind != "write" || !strings.Contains(string(cmds[1].Data), "hi") {
		t.Fatalf("the computer got %+v", cmds)
	}
	var spec chat.Spec
	json.Unmarshal(cmds[0].Data, &spec)
	if spec.Model != "m-2" || spec.Permission != "manual" || spec.Resume != "" || spec.Idle != config.DefaultChatIdle {
		t.Errorf("spec = %+v", spec)
	}
	k.s.Store.Add(store.Task{Source: "/code/api", Text: "a task", Machine: "desk"})
	if body := w.claim("desk", 1, nil); strings.Contains(body, "a task") {
		t.Errorf("the computer took a task while a conversation takes its only slot: %s", body)
	}
	if code, body := k.do("POST", "/api/chats", `{"where":"desk"}`); code != http.StatusConflict || !strings.Contains(body, "desk has no free slot") {
		t.Errorf("a second conversation on desk = %d %s", code, body)
	}

	lines := `{"lines":[{"type":"system","subtype":"init","session_id":"s-desk"},{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}},` +
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Hello"}]}},{"type":"result","subtype":"success","total_cost_usd":0.1}]}`
	other := k.worker("laptop", 1)
	if code, _ := other.do("POST", "/api/worker/chats/"+c.ID+"/lines", lines); code != http.StatusForbidden {
		t.Errorf("another computer sent its lines: %d", code)
	}
	if code, body := w.do("POST", "/api/worker/chats/"+c.ID+"/lines", lines); code != http.StatusOK {
		t.Fatalf("lines = %d %s", code, body)
	}
	evs := k.waitChat(c.ID, "the turn", turns(1))
	if want := []string{"user", "text", "cost", "turn_end"}; !slices.Equal(eventKinds(evs), want) || k.chatState(c.ID).Session != "s-desk" {
		t.Errorf("events = %v", eventKinds(evs))
	}

	// kamar worker restarts: it runs nothing, and the next message starts the conversation again in its session.
	w.poll()
	if got := k.chatState(c.ID); got.Running || got.State != store.ChatIdle {
		t.Errorf("after the restart, the conversation = %+v", got)
	}
	k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"again"}`)
	cmds = w.poll()
	json.Unmarshal(cmds[0].Data, &spec)
	if len(cmds) != 2 || cmds[0].Kind != "start" || spec.Resume != "s-desk" {
		t.Errorf("after the restart the computer got %+v", cmds)
	}
	if code, _ := w.do("POST", "/api/worker/chats/"+c.ID+"/ended", `{"why":"failed","error":"claude: not found"}`); code != http.StatusOK {
		t.Fatal(code)
	}
	evs = k.chatEventsOf(c.ID)
	if last := evs[len(evs)-1]; last.Code != chat.NoticeEnded || last.Text != "claude: not found" || k.chatState(c.ID).State != store.ChatIdle {
		t.Errorf("a conversation that failed there: %+v", last)
	}
}

func TestAConversationWhoseComputerWentOffGoesOnOnTheServer(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	w := k.worker("desk", 2)
	c := k.newChat(`{"text":"Fix the login"}`)
	w.poll()
	w.do("POST", "/api/worker/chats/"+c.ID+"/lines", `{"lines":[{"type":"assistant","message":{"content":[{"type":"text","text":"Looking at auth.go."}]}}]}`)
	k.s.checkChats(time.Now())
	if k.chatState(c.ID).Lost {
		t.Fatal("lost while its computer is on")
	}
	k.s.checkChats(time.Now().Add(2 * store.MachineGone))
	got := k.chatState(c.ID)
	if !got.Lost || got.State != store.ChatClosed || got.Running {
		t.Fatalf("with its computer off: %+v", got)
	}
	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"go on"}`); code != http.StatusConflict {
		t.Errorf("it took a message: %d", code)
	}
	code, body := k.do("POST", "/api/chats/"+c.ID+"/continue", `{}`)
	var n store.ClaudeChat
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &n) != nil || n.Machine != "" || n.Follows != c.ID || n.Title != "Fix the login" {
		t.Fatalf("continue = %d %s", code, body)
	}
	k.waitChat(n.ID, "its first turn", turns(1))
	stdin := chattest.Read(t, dir, "stdin")
	for _, want := range []string{"desk", "User: Fix the login", "Claude: Looking at auth.go."} {
		if !strings.Contains(stdin, want) {
			t.Errorf("the new conversation was not told %q:\n%s", want, stdin)
		}
	}
}

func TestAComputerThatDoesNotStartAConversationLeavesItWaiting(t *testing.T) {
	k := setup(t)
	k.pair()
	k.worker("desk", 1)
	c := k.newChat(`{"text":"hi"}`)
	k.s.checkChats(time.Now().Add(chatStartPatience + time.Second))
	got := k.chatState(c.ID)
	evs := k.chatEventsOf(c.ID)
	if got.Running || got.Lost || got.State != store.ChatIdle || evs[len(evs)-1].Code != chat.NoticeNotStarted {
		t.Errorf("a conversation its computer did not start: %+v %+v", got, evs)
	}
}

func TestAWorkerWaitsForWhatItIsToDo(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 1)
	var wg sync.WaitGroup
	var cmds []store.ChatCommand
	wg.Add(1)
	start := time.Now()
	go func() {
		defer wg.Done()
		code, body := w.do("POST", "/api/worker/chats/poll", `{"running":[],"wait":10}`)
		var out struct{ Commands []store.ChatCommand }
		if code == http.StatusOK {
			json.Unmarshal([]byte(body), &out)
		}
		cmds = out.Commands
	}()
	time.Sleep(200 * time.Millisecond)
	k.newChat(`{}`)
	wg.Wait()
	if len(cmds) != 1 || cmds[0].Kind != "start" || time.Since(start) > 5*time.Second {
		t.Errorf("after %s the computer got %+v", time.Since(start), cmds)
	}
}

func TestAComputerClosesWhatItRunsThatKamarNoLongerHasItRun(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 2)
	c := k.newChat(`{"text":"hi"}`)
	w.poll()
	if cmds := w.poll(c.ID); len(cmds) != 0 {
		t.Errorf("a conversation it runs as kamar has it run got %+v", cmds)
	}
	k.s.checkChats(time.Now().Add(2 * store.MachineGone))
	cmds := w.poll(c.ID)
	if len(cmds) != 1 || cmds[0].Kind != "close" || cmds[0].Chat != c.ID {
		t.Errorf("back on, with the lost conversation still running there, the computer got %+v", cmds)
	}
}

func TestTheGitHubTokenOfAConversationIsLentAsItIsHandedAndNeverKept(t *testing.T) {
	k := setup(t)
	k.pair()
	t.Setenv("HOME", t.TempDir())
	tokenFile := filepath.Join(t.TempDir(), "github-token")
	os.WriteFile(tokenFile, []byte("ghp_secret_test\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return tokenFile, nil }}}
	w := k.worker("desk", 1)
	k.newChat(`{"repo":"api"}`)
	var kept int
	k.s.Store.DB().QueryRow(`SELECT COUNT(*) FROM chat_commands WHERE data LIKE '%ghp_secret_test%'`).Scan(&kept)
	if kept != 0 {
		t.Errorf("the store keeps the token in %d commands", kept)
	}
	cmds := w.poll()
	if len(cmds) != 1 || cmds[0].Kind != "start" {
		t.Fatalf("the computer got %+v", cmds)
	}
	var spec chat.Spec
	json.Unmarshal(cmds[0].Data, &spec)
	if spec.Repo != "/code/api" || spec.GitHub != "ghp_secret_test" {
		t.Errorf("the start handed = %+v", spec)
	}
	k.s.Store.DB().QueryRow(`SELECT COUNT(*) FROM chat_commands WHERE data LIKE '%ghp_secret_test%'`).Scan(&kept)
	if kept != 0 {
		t.Errorf("once handed, the store keeps the token in %d commands", kept)
	}
}

func (k *kit) chatList(query string) []string {
	k.t.Helper()
	code, out := k.do("GET", "/api/chats"+query, "")
	var cs []store.ClaudeChat
	if code != http.StatusOK || json.Unmarshal([]byte(out), &cs) != nil {
		k.t.Fatalf("listing = %d %s", code, out)
	}
	var titles []string
	for _, c := range cs {
		titles = append(titles, c.Title)
	}
	return titles
}

func TestTheUserRenamesPinsAndArchivesConversations(t *testing.T) {
	k := setup(t)
	k.pair()
	id := map[string]string{}
	for _, title := range []string{"old", "middle", "new"} {
		c, err := k.s.Store.AddChat(store.ClaudeChat{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		id[title] = c.ID
		time.Sleep(2 * time.Millisecond)
	}
	k.s.Store.AddChatEvent(id["old"], chat.User, json.RawMessage(`{"kind":"user","text":"hello"}`), time.Now())
	if got := k.chatList(""); !slices.Equal(got, []string{"old", "new", "middle"}) {
		t.Fatalf("list = %v", got)
	}
	updated := k.chatState(id["middle"]).Updated

	if code, body := k.do("POST", "/api/chats/"+id["middle"]+"/pin", `{"pinned":true}`); code != http.StatusOK || !strings.Contains(body, `"pinned":true`) {
		t.Fatalf("pinning = %d %s", code, body)
	}
	if got := k.chatList(""); !slices.Equal(got, []string{"middle", "old", "new"}) {
		t.Errorf("with middle pinned = %v", got)
	}

	if code, body := k.do("POST", "/api/chats/"+id["middle"]+"/title", `{"title":"  the\nplan  "}`); code != http.StatusOK || !strings.Contains(body, `"title":"the plan"`) {
		t.Fatalf("renaming = %d %s", code, body)
	}
	k.s.Store.SetChatTitle(id["middle"], "Claude's title", true)
	if c := k.chatState(id["middle"]); c.Title != "the plan" || !c.Updated.Equal(updated) {
		t.Errorf("renamed = %q, updated %v then %v", c.Title, updated, c.Updated)
	}
	if code, _ := k.do("POST", "/api/chats/"+id["middle"]+"/title", `{"title":"  "}`); code != http.StatusBadRequest {
		t.Errorf("renaming to nothing = %d", code)
	}
	if code, _ := k.do("POST", "/api/chats/nope/title", `{"title":"x"}`); code != http.StatusNotFound {
		t.Errorf("renaming no conversation = %d", code)
	}

	if code, body := k.do("POST", "/api/chats/"+id["old"]+"/archive", `{"archived":true}`); code != http.StatusOK || !strings.Contains(body, `"archived":true`) {
		t.Fatalf("archiving = %d %s", code, body)
	}
	if got := k.chatList(""); !slices.Equal(got, []string{"the plan", "new"}) {
		t.Errorf("with old archived = %v", got)
	}
	if got := k.chatList("?archived=1"); !slices.Equal(got, []string{"old"}) {
		t.Errorf("archived = %v", got)
	}
	if evs := k.chatEventsOf(id["old"]); len(evs) != 1 || evs[0].Text != "hello" {
		t.Errorf("the archived conversation kept %+v", evs)
	}
	if got := k.chatList("?state=idle"); len(got) != 3 {
		t.Errorf("by state, the archived ones too = %v", got)
	}
	if code, _ := k.do("POST", "/api/chats/"+id["old"]+"/archive", `{"archived":false}`); code != http.StatusOK {
		t.Fatalf("unarchiving = %d", code)
	}
	if got := k.chatList(""); !slices.Equal(got, []string{"the plan", "old", "new"}) {
		t.Errorf("back = %v", got)
	}
	if got := k.chatList("?archived=1"); len(got) != 0 {
		t.Errorf("archived after = %v", got)
	}

	k.do("POST", "/api/chats/"+id["middle"]+"/pin", `{"pinned":false}`)
	if got := k.chatList(""); !slices.Equal(got, []string{"old", "new", "the plan"}) {
		t.Errorf("unpinned = %v", got)
	}
}

func TestAConversationChangesItsPermissionMode(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.newChat(`{}`)
	chattest.Eventually(t, "claude to start", func() bool { return chattest.Read(t, dir, "args") != "" })
	// Its list of tasks, which the app shows as steps, needs this under -p. The double writes its environment after
	// its arguments.
	chattest.Eventually(t, "claude's environment to turn on its list of tasks", func() bool {
		return strings.Contains(chattest.Read(t, dir, "env"), "CLAUDE_CODE_ENABLE_TODO_TOOLS=1")
	})
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/mode", `{"mode":"yolo"}`); code != http.StatusBadRequest {
		t.Errorf("a mode Claude Code does not have = %d %s", code, out)
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/mode", `{"mode":"plan"}`); code != http.StatusOK {
		t.Fatalf("changing to plan = %d %s", code, out)
	}
	chattest.Eventually(t, "Claude Code to hear of it", func() bool {
		return strings.Contains(chattest.Read(t, dir, "stdin"), `"mode":"plan","subtype":"set_permission_mode"`)
	})
	if got := k.chatState(c.ID); got.Permission != "plan" {
		t.Errorf("kept mode = %q", got.Permission)
	}
}

func TestAModeClaudeCodeRefusesIsPutBack(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{}`)
	k.waitChat(c.ID, "claude to start", func(c store.ClaudeChat, _ []chat.Event) bool { return c.Running && c.State == store.ChatIdle })
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/mode", `{"mode":"bypassPermissions"}`); code != http.StatusOK {
		t.Fatalf("changing the mode = %d %s", code, out)
	}
	k.waitChat(c.ID, "the mode it was in, with why", func(got store.ClaudeChat, evs []chat.Event) bool {
		return got.Permission == c.Permission && slices.ContainsFunc(evs, func(e chat.Event) bool {
			return e.Code == chat.NoticeModeKept && strings.Contains(e.Text, "bypassPermissions")
		})
	})
}

func TestAnApprovedPlanLeavesPlanMode(t *testing.T) {
	for _, decision := range []string{"allow", "deny"} {
		t.Run(decision, func(t *testing.T) {
			k := setup(t)
			k.pair()
			dir := k.chats()
			c := k.newChat(`{"where":"server","permission":"plan","text":"PLAN it"}`)
			k.waitChat(c.ID, "the plan", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State == store.ChatWaiting })
			if code, body := k.do("POST", "/api/chats/"+c.ID+"/permissions/p-2", fmt.Sprintf(`{"decision":%q}`, decision)); code != http.StatusOK {
				t.Fatalf("answering = %d %s", code, body)
			}
			k.waitChat(c.ID, "the turn's end", turns(1))
			want := "plan"
			if decision == "allow" {
				want = k.s.afterPlan()
			}
			if got := k.chatState(c.ID); got.Permission != want {
				t.Errorf("mode after %s = %q, want %q", decision, got.Permission, want)
			}
			asked := strings.Contains(chattest.Read(t, dir, "stdin"), `"mode":"`+want+`","subtype":"set_permission_mode"`)
			if asked != (decision == "allow") {
				t.Errorf("Claude Code asked to leave plan mode = %v", asked)
			}
		})
	}
}

func TestAConversationTurnsItsFastModeOn(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.newChat(`{"text":"hi"}`)
	k.waitChat(c.ID, "the turn", turns(1))
	fast := func() string {
		_, out := k.do("GET", "/api/chats/"+c.ID, "")
		var v struct{ Chat chatView }
		_ = json.Unmarshal([]byte(out), &v)
		return v.Chat.Fast
	}
	if got := fast(); got != "off" {
		t.Errorf("fast mode Claude Code said = %q", got)
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/fast", `{"on":true}`); code != http.StatusOK {
		t.Fatalf("turning it on = %d %s", code, out)
	}
	chattest.Eventually(t, "Claude Code to hear of it", func() bool {
		return strings.Contains(chattest.Read(t, dir, "stdin"), `"settings":{"fastMode":true},"subtype":"apply_flag_settings"`)
	})
	if got := fast(); got != "on" {
		t.Errorf("fast mode after turning it on = %q", got)
	}
}

// Which files open inline is attach.OpensAs's, tested with it.
func TestAFileTheAgentShowedOpensInlineOnlyWhenAsked(t *testing.T) {
	// Opened beside the thread, a PDF goes without a sandbox, where the browser's viewer shows nothing; an HTML page in
	// one, with its own styles and images but no script.
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{}`)
	dir := k.s.attachmentsDir(c.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"a1-doc.pdf": "%PDF-1.7\n", "a2-report.html": "<!doctype html><p>hi</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code, h, _ := k.get("/api/chats/" + c.ID + "/files/a1-doc.pdf?inline=1")
	if code != http.StatusOK || h.Get("Content-Type") != "application/pdf" || h.Get("Content-Security-Policy") != "" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the PDF = %d %v", code, h)
	}
	code, h, _ = k.get("/api/chats/" + c.ID + "/files/a1-doc.pdf")
	if code != http.StatusOK || h.Get("Content-Type") != "application/octet-stream" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Errorf("the PDF downloaded = %d %v", code, h)
	}
	code, h, _ = k.get("/api/chats/" + c.ID + "/files/a2-report.html?inline=1")
	if csp := h.Get("Content-Security-Policy"); code != http.StatusOK || h.Get("Content-Type") != "text/html; charset=utf-8" ||
		!strings.HasSuffix(csp, "; sandbox") || !strings.Contains(csp, "style-src 'unsafe-inline'") || strings.Contains(csp, "script-src") {
		t.Errorf("the HTML page = %d %v", code, h)
	}
}

func TestAConversationTakesAnotherModelAndEffort(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	if code, out := k.do("POST", "/api/chats", `{"effort":"huge"}`); code != http.StatusBadRequest {
		t.Errorf("an effort Claude Code does not take = %d %s", code, out)
	}
	c := k.newChat(`{"model":"opus","effort":"low"}`)
	chattest.Eventually(t, "claude to start", func() bool {
		return strings.Contains(chattest.Read(t, dir, "args"), "--model\nopus\n--effort\nlow\n")
	})
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/model", `{"effort":"huge"}`); code != http.StatusBadRequest {
		t.Errorf("changing to an effort Claude Code does not take = %d %s", code, out)
	}
	change := func(body string) {
		t.Helper()
		if code, out := k.do("POST", "/api/chats/"+c.ID+"/model", body); code != http.StatusOK {
			t.Fatalf("changing the model with %s = %d %s", body, code, out)
		}
	}
	// goesOn waits for what Claude Code says it goes on with: its models have a number the ones asked for have not.
	goesOn := func(model, effort string) {
		t.Helper()
		chattest.Eventually(t, "the model "+model+" and the effort "+effort, func() bool {
			got := k.chatState(c.ID)
			return got.Model == model && got.Effort == effort
		})
	}
	notices := func() (out []string) {
		_, got := k.do("GET", "/api/chats/"+c.ID, "")
		var read struct{ Events []chat.Event }
		if err := json.Unmarshal([]byte(got), &read); err != nil {
			t.Fatal(err)
		}
		for _, e := range read.Events {
			if e.Kind == chat.Notice {
				out = append(out, e.Code+": "+e.Text)
			}
		}
		return out
	}
	change(`{"model":"sonnet","effort":"high"}`)
	goesOn("claude-sonnet-1", "high")
	asked := strings.Count(chattest.Read(t, dir, "stdin"), `"set_model"`)
	change(`{"effort":"max"}`)
	goesOn("claude-sonnet-1", "max")
	change(`{"model":"claude-sonnet-1","effort":"low"}`)
	goesOn("claude-sonnet-1", "low")
	if n := strings.Count(chattest.Read(t, dir, "stdin"), `"set_model"`); n != asked {
		t.Errorf("changing only the effort asked for the model %d times", n-asked)
	}
	if got := notices(); len(got) != 0 {
		t.Errorf("a change Claude Code takes leaves the notices %q", got)
	}

	change(`{"effort":"xhigh"}`)
	chattest.Eventually(t, "the effort it did not take", func() bool { return len(notices()) == 1 })
	goesOn("claude-sonnet-1", "low")
	change(`{"model":"nope"}`)
	chattest.Eventually(t, "the model it did not take", func() bool { return len(notices()) == 2 })
	goesOn("claude-sonnet-1", "low")
	want := []string{"model_kept: Claude Code goes on with the effort low, not xhigh", "model_kept: Model 'nope' not found"}
	if got := notices(); !slices.Equal(got, want) {
		t.Errorf("notices %q, want %q", got, want)
	}
	if _, list := k.do("GET", "/api/chats", ""); strings.Contains(list, `"failed":true`) {
		t.Errorf("a model it did not take counts as a turn that failed: %s", list)
	}

	// Claude Code does what it is asked at once: one that says what it goes on with before the model changed says the old.
	change(`{"model":"late"}`)
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "wake"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	goesOn("claude-late-1", "low")

	change(`{"model":"","effort":""}`)
	goesOn("claude-default-1", "")
	if in := chattest.Read(t, dir, "stdin"); !strings.Contains(in, `"model":"default","subtype":"set_model"`) || !strings.Contains(in, `"effortLevel":null`) {
		t.Error("Claude Code was not asked for its own model and effort")
	}
}

// Claude Code answers the first of two changes in a row after the second: it is asked what it goes on with after both.
func TestAConversationTakesTwoChangesOfModelInARow(t *testing.T) {
	for model, want := range map[string]struct{ model, notice string }{
		"late":      {model: "claude-late-1"},
		"late-nope": {model: "claude-fake-1", notice: "Model 'late-nope' not found"},
	} {
		t.Run(model, func(t *testing.T) {
			k := setup(t)
			k.pair()
			dir := k.chats()
			c := k.newChat(`{"effort":"low","text":"Hi"}`)
			k.waitChat(c.ID, "the first answer", func(c store.ClaudeChat, _ []chat.Event) bool {
				return c.Model == "claude-fake-1" && c.State == store.ChatIdle
			})
			for _, body := range []string{`{"model":"` + model + `"}`, `{"effort":"high"}`} {
				if code, out := k.do("POST", "/api/chats/"+c.ID+"/model", body); code != http.StatusOK {
					t.Fatalf("changing the model with %s = %d %s", body, code, out)
				}
			}
			chattest.Eventually(t, "the effort", func() bool { return strings.Contains(chattest.Read(t, dir, "stdin"), `"effortLevel":"high"`) })
			time.Sleep(100 * time.Millisecond)
			if strings.Contains(chattest.Read(t, dir, "stdin"), `"get_settings"`) {
				t.Error("Claude Code is asked what it goes on with before it answered both")
			}
			if err := os.WriteFile(filepath.Join(dir, "wake"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			k.waitChat(c.ID, "what Claude Code goes on with", func(c store.ClaudeChat, _ []chat.Event) bool {
				return strings.Contains(chattest.Read(t, dir, "stdin"), `"get_settings"`) && c.Model == want.model && c.Effort == "high"
			})
			// What it says of the one refused is kept before Claude Code is asked, so it is read after: the events waitChat
			// gives were read before it saw the question.
			var notice string
			for _, e := range k.chatEventsOf(c.ID) {
				if e.Code == chat.NoticeModelKept {
					notice += e.Text
				}
			}
			if notice != want.notice {
				t.Errorf("the conversation says %q, want %q", notice, want.notice)
			}
		})
	}
}

func TestTheCommandsClaudeTakesAreKeptForTheNextConversation(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	if code, out := k.do("GET", "/api/chats/commands", ""); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
		t.Errorf("before any conversation = %d %s", code, out)
	}
	k.newChat(`{}`)
	want := `{"name":"review","description":"Review a change","argumentHint":"[n]"}`
	chattest.Eventually(t, "the commands", func() bool {
		_, out := k.do("GET", "/api/chats/commands", "")
		return strings.Contains(out, want)
	})
}

// Claude Code answers a change of model while it writes: one it refuses neither cuts the answer nor hides how a turn ended.
func TestAnEffortRefusedInTheMiddleOfAnAnswerLeavesTheAnswerAsItWas(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 1)
	c := k.newChat(`{"effort":"low","text":"hi"}`)
	w.poll()
	list := func() map[string]any {
		_, out := k.do("GET", "/api/chats", "")
		var cs []map[string]any
		if err := json.Unmarshal([]byte(out), &cs); err != nil || len(cs) != 1 {
			t.Fatalf("the list = %s", out)
		}
		return cs[0]
	}
	// refuse has the user pick xhigh, which Claude Code says it took, going on with low.
	refuse := func() {
		t.Helper()
		if code, out := k.do("POST", "/api/chats/"+c.ID+"/model", `{"effort":"xhigh"}`); code != http.StatusOK {
			t.Fatalf("picking an effort = %d %s", code, out)
		}
		for _, response := range []string{`{}`, `{"applied":{"model":"claude-fake-1","effort":"low"}}`} {
			cmds := w.poll(c.ID)
			id := regexp.MustCompile(`kamar-[0-9a-f]+-[a-z]+`).FindString(string(cmds[len(cmds)-1].Data))
			w.lines(c.ID, fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":%q,"response":%s}}`, id, response))
		}
	}
	delta := func(text string) string {
		return fmt.Sprintf(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":%q}}}`, text)
	}
	app := &follower{}
	read := k.openStream("/api/chats/" + c.ID + "/events?after=0")
	w.lines(c.ID, `{"type":"system","subtype":"init","session_id":"s-desk","model":"claude-fake-1"},
		{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t-1","name":"Read","input":{}}]}},`+delta("Half an "))
	refuse()
	if got := list()["tool"]; got != "Read" {
		t.Errorf("after the notice, the list says it uses %v", got)
	}
	w.lines(c.ID, delta("answer"))
	read(func(e Event) bool { app.takes(t, e); return app.draft == "Half an answer" })
	w.lines(c.ID, `{"type":"assistant","message":{"content":[{"type":"text","text":"Half an answer"}]}},{"type":"result","subtype":"success","is_error":true,"result":"no credit"}`)
	evs := k.chatEventsOf(c.ID)
	if want := []string{"user", "tool_use", "notice", "text", "cost", "turn_end"}; !slices.Equal(eventKinds(evs), want) || evs[3].Text != "Half an answer" {
		t.Errorf("the conversation has %v, want %v: %+v", eventKinds(evs), want, evs)
	}

	refuse()
	if evs = k.chatEventsOf(c.ID); evs[len(evs)-1].Code != chat.NoticeModelKept {
		t.Fatalf("the conversation does not say what Claude Code did not take: %v", eventKinds(evs))
	}
	if got := list()["failed"]; got != true {
		t.Errorf("after the notice, the list says of the turn that failed: %v", got)
	}
}

func TestTheCommandsAreThoseOfTheComputerAConversationRunsOn(t *testing.T) {
	k := setup(t)
	k.pair()
	says := func(w *worker, name string) store.ClaudeChat {
		t.Helper()
		c := k.newChat(`{"text":"hi"}`)
		w.poll()
		w.lines(c.ID, fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":"kamar-commands","response":{"commands":[{"name":%q}]}}}`, name))
		return c
	}
	desk := k.worker("desk", 1)
	onDesk := says(desk, "of-desk")
	laptop := k.worker("laptop", 1)
	// A new one would go to the laptop, which has said none: those of the desk may not be there.
	if code, out := k.do("GET", "/api/chats/commands?repo=", ""); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
		t.Errorf("the commands of a computer that has said none = %d %s", code, out)
	}
	onLaptop := says(laptop, "of-laptop")
	if onDesk.Machine != "desk" || onLaptop.Machine != "laptop" {
		t.Fatalf("they run on %s and %s", onDesk.Machine, onLaptop.Machine)
	}
	offers := func(query, want string) {
		t.Helper()
		if code, out := k.do("GET", "/api/chats/commands?"+query, ""); code != http.StatusOK || out != `[{"name":"`+want+`"}]`+"\n" {
			t.Errorf("the commands of %s = %d %s, want %s", query, code, out, want)
		}
	}
	offers("chat="+onDesk.ID, "of-desk")
	offers("chat="+onLaptop.ID, "of-laptop")
	if code, _ := k.do("GET", "/api/chats/commands?chat=none", ""); code != http.StatusNotFound {
		t.Errorf("those of no conversation = %d", code)
	}
	// A new one has those of where it would run.
	for _, c := range []struct {
		store.ClaudeChat
		says string
	}{{onLaptop, "of-laptop"}, {onDesk, "of-desk"}} {
		other := onDesk
		if c.ID == onDesk.ID {
			other = onLaptop
		}
		_ = k.s.Store.SetChatRunning(c.ID, false)
		_ = k.s.Store.SetChatRunning(other.ID, true)
		offers("repo=", c.says)
	}

	// Said again, the same ones change nothing the apps would load their lists again for.
	before, err := k.s.Store.Version()
	if err != nil {
		t.Fatal(err)
	}
	for w, c := range map[*worker]store.ClaudeChat{desk: onDesk, laptop: onLaptop} {
		w.lines(c.ID, fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":"kamar-commands","response":{"commands":[{"name":"of-%s"}]}}}`, c.Machine))
	}
	if after, _ := k.s.Store.Version(); after != before {
		t.Error("the same commands said again count as a change")
	}
}

func TestAForkGoesOnFromTheMessageChosen(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.newChat(`{"text":"Fix the login"}`)
	k.waitChat(c.ID, "its first turn", turns(1))
	k.do("POST", "/api/chats/"+c.ID+"/messages", `{"text":"Now the signup"}`)
	k.waitChat(c.ID, "its second turn", turns(2))
	var first chat.Event
	for _, e := range k.chatEventsOf(c.ID) {
		if e.Kind == chat.User && e.Text == "Fix the login" {
			first = e
		}
	}
	if first.Seq == 0 {
		t.Fatal("no first message")
	}
	code, body := k.do("POST", "/api/chats/"+c.ID+"/fork", fmt.Sprintf(`{"seq":%d}`, first.Seq))
	var n store.ClaudeChat
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &n) != nil || n.ID == c.ID || n.Machine != "" || !strings.HasPrefix(n.Title, "Fork: ") {
		t.Fatalf("fork = %d %s", code, body)
	}
	k.waitChat(n.ID, "its first turn", turns(1))
	stdin := chattest.Read(t, dir, "stdin")
	_, told, _ := strings.Cut(stdin, "is a fork of another one")
	if !strings.Contains(told, "User: Fix the login") || strings.Contains(told, "Now the signup") {
		t.Errorf("the fork was not told only what came until the message chosen:\n%s", stdin)
	}
	if code, _ := k.do("POST", "/api/chats/nope/fork", `{}`); code != http.StatusNotFound {
		t.Errorf("a fork of a conversation that is not there = %d", code)
	}
}

func TestUpToCutsAfterTheEventChosen(t *testing.T) {
	evs := []chat.Event{{Seq: 1}, {Seq: 2}, {Seq: 3}}
	if got := upTo(evs, 2); len(got) != 2 {
		t.Errorf("up to 2: %+v", got)
	}
	if got := upTo(evs, 0); len(got) != 3 {
		t.Errorf("up to 0: %+v", got)
	}
}

func TestSearchingTheConversationsTakesToTheMessage(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{"text":"Rename the checkout button"}`)
	k.waitChat(c.ID, "its first turn", turns(1))
	code, body := k.do("GET", "/api/chats/search?q=CHECKOUT", "")
	var hits []store.ChatHit
	if code != http.StatusOK || json.Unmarshal([]byte(body), &hits) != nil || len(hits) != 1 || hits[0].Chat != c.ID || hits[0].Seq == 0 || hits[0].Kind != chat.User {
		t.Fatalf("search = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/chats/search?q=", ""); code != http.StatusOK || strings.TrimSpace(body) != "[]" {
		t.Errorf("an empty search = %d %s", code, body)
	}
}

func TestTheListSaysWhenAConversationLastSettled(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{"text":"LIST the files"}`)
	k.waitChat(c.ID, "its first turn", turns(1))
	settled := func() (time.Time, time.Time) {
		_, body := k.do("GET", "/api/chats", "")
		var list []struct {
			ID      string    `json:"id"`
			Updated time.Time `json:"updated"`
			Settled time.Time `json:"settled"`
		}
		json.Unmarshal([]byte(body), &list)
		for _, l := range list {
			if l.ID == c.ID {
				return l.Settled, l.Updated
			}
		}
		t.Fatalf("not listed: %s", body)
		return time.Time{}, time.Time{}
	}
	var end time.Time
	for _, e := range k.chatEventsOf(c.ID) {
		if e.Kind == chat.TurnEnd {
			end = e.At
		}
	}
	at, _ := settled()
	if end.IsZero() || !at.Equal(end) {
		t.Fatalf("settled %v, the turn ended %v", at, end)
	}
	// What kamar does to a conversation without a turn, as when it restarts, moves when it changed but not this.
	time.Sleep(10 * time.Millisecond)
	if err := k.s.Store.SetChatRunning(c.ID, false); err != nil {
		t.Fatal(err)
	}
	if again, updated := settled(); !again.Equal(end) || !updated.After(end) {
		t.Errorf("after it stopped running: settled %v, updated %v, the turn ended %v", again, updated, end)
	}
}

func TestTheStreamsAskWhatIsInBetweenNeitherToCompressNorToHoldThem(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	c := k.newChat(`{"where":"server","text":"hi"}`)
	for _, path := range []string{"/api/chats/" + c.ID + "/events", "/api/events"} {
		req, _ := http.NewRequest("GET", k.url+path, nil)
		req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		res, err := k.client.Do(req.WithContext(ctx))
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if got := res.Header.Get("Cache-Control"); !strings.Contains(got, "no-transform") || !strings.Contains(got, "no-cache") {
			t.Errorf("%s: Cache-Control = %q", path, got)
		}
		if got := res.Header.Get("X-Accel-Buffering"); got != "no" {
			t.Errorf("%s: X-Accel-Buffering = %q", path, got)
		}
		res.Body.Close()
		cancel()
	}
}
