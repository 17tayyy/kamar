package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// apart are the lines of a turn that leaves a subagent in the background, of the call a-2.
const apart = `{"type":"system","subtype":"init","session_id":"s-desk"},
	{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a-2","name":"Agent","input":{"description":"Look around","run_in_background":true}}]}},
	{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a-2","content":"Launched."}]}},
	{"type":"result","subtype":"success"}`

func (w *worker) lines(id, lines string) {
	w.k.t.Helper()
	if code, body := w.do("POST", "/api/worker/chats/"+id+"/lines", `{"lines":[`+lines+`]}`); code != http.StatusOK {
		w.k.t.Fatalf("lines = %d %s", code, body)
	}
}

// ends are how the subagents in the background ended, as the thread says.
func ends(evs []chat.Event) string {
	var out []string
	for _, e := range evs {
		if e.Kind == chat.SubagentEnd {
			out = append(out, fmt.Sprintf("%s of %q, error %v: %q", e.ToolID, e.Parent, e.IsError, e.Text))
		}
	}
	return strings.Join(out, ", ")
}

const cutShort = `a-2 of "", error true: ""`

func TestASubagentInTheBackgroundEndsWithItsClaudeCode(t *testing.T) {
	for name, stop := range map[string]func(k *kit, id string){
		"stopped between turns": func(k *kit, id string) { k.s.chatHost().Close(id) },
		"archived": func(k *kit, id string) {
			if code, out := k.do("POST", "/api/chats/"+id+"/archive", `{"archived":true}`); code != http.StatusOK {
				k.t.Fatalf("archiving it = %d %s", code, out)
			}
		},
		"closed": func(k *kit, id string) {
			if code, out := k.do("POST", "/api/chats/"+id+"/close", `{}`); code != http.StatusOK {
				k.t.Fatalf("closing it = %d %s", code, out)
			}
			// Its worktree goes in the background, with git at work in the repository until its branch is gone and the
			// repository let go: the test's folders go only after it.
			c, err := k.s.Store.GetChat(id)
			if err != nil {
				k.t.Fatal(err)
			}
			chattest.Eventually(k.t, "its branch to go", func() bool { return !strings.Contains(branchesOf(k.t, c.Repo), chat.Branch(id)) })
			repo.Locked(c.Repo, func() {})
		},
		"cut by a server that starts again": func(k *kit, id string) { k.s.settleChats() },
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.shopChats()
			c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"APART please"}`)
			evs := k.waitChat(c.ID, "its turn", turns(1))
			if got := ends(evs); got != "" || !slices.ContainsFunc(evs, func(e chat.Event) bool { return e.ToolID == "a-2" && e.Background }) {
				t.Fatalf("while it goes on, its thread says it ended: %s: %+v", got, evs)
			}
			stop(k, c.ID)
			evs = k.waitChat(c.ID, "the subagent's end", func(_ store.ClaudeChat, evs []chat.Event) bool { return ends(evs) != "" })
			if got := ends(evs); got != cutShort {
				t.Errorf("its subagents ended: %s", got)
			}
			k.s.settleChats()
			if got := ends(k.chatEventsOf(c.ID)); got != cutShort {
				t.Errorf("looked at again, its subagents ended: %s", got)
			}
		})
	}
}

func TestASubagentInTheBackgroundOfAComputerThatWentOffEnds(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"hi"}`)
	w.poll()
	w.lines(c.ID, apart)
	k.s.checkChats(time.Now().Add(2 * store.MachineGone))
	evs := k.chatEventsOf(c.ID)
	if got := ends(evs); got != cutShort || evs[len(evs)-1].Code != chat.NoticeLost {
		t.Errorf("its subagents ended: %s: %v", got, eventKinds(evs))
	}
}

// A computer starts a conversation again by itself when the user says something while it stops, and no end is heard of.
func TestASubagentInTheBackgroundEndsWhenItsClaudeCodeStartsAgain(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"hi"}`)
	w.poll()
	w.lines(c.ID, `{"type":"kamar_account","claude_config":""},`+apart)
	if got := ends(k.chatEventsOf(c.ID)); got != "" {
		t.Errorf("while it goes on, its subagents ended: %s", got)
	}
	w.lines(c.ID, `{"type":"kamar_account","claude_config":"/home/me/.claude-chats"}`)
	if got := ends(k.chatEventsOf(c.ID)); got != cutShort || !k.chatState(c.ID).Running {
		t.Errorf("its subagents ended: %s", got)
	}
}

// The server that starts again has read none of the lines before, and the subagent goes on at the user's computer.
func TestAServerThatStartsAgainHearsTheSubagentsOfAComputerEnd(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"hi"}`)
	w.poll()
	w.lines(c.ID, apart)
	k.s.drafts.mu.Lock()
	k.s.drafts.readers = nil
	k.s.drafts.mu.Unlock()
	k.s.settleChats()
	done := `{"type":"system","subtype":"task_notification","tool_use_id":"a-2","status":"completed","summary":"All fine"}`
	w.lines(c.ID, done+`,`+done+`,{"type":"system","subtype":"task_notification","tool_use_id":"t-9","status":"completed","summary":"A command"}`)
	if got := ends(k.chatEventsOf(c.ID)); got != `a-2 of "", error false: "All fine"` {
		t.Errorf("its subagents ended: %s", got)
	}
	w.do("POST", "/api/worker/chats/"+c.ID+"/ended", `{"why":"closed"}`)
	if got := ends(k.chatEventsOf(c.ID)); strings.Contains(got, "true") {
		t.Errorf("the one that had ended ends again: %s", got)
	}
}

// follower is an app that shows a conversation from its stream as the web does: it takes a fragment or a draft only when
// it goes after the latest event the app has.
type follower struct {
	last  int64
	kinds []string
	draft string
}

func (f *follower) takes(t *testing.T, e Event) {
	t.Helper()
	data, _ := json.Marshal(e.Data)
	switch e.Type {
	case "event":
		var ev chat.Event
		if err := json.Unmarshal(data, &ev); err != nil {
			t.Fatal(err)
		}
		switch {
		case ev.Seq > 0:
			f.last, f.draft, f.kinds = ev.Seq, "", append(f.kinds, ev.Kind)
		case ev.Kind == chat.Delta && ev.After == f.last:
			f.draft += ev.Text
		case ev.Kind == chat.Delta:
			t.Errorf("a fragment after %d came to an app that has up to %d", ev.After, f.last)
		}
	case "draft":
		var d draft
		if err := json.Unmarshal(data, &d); err != nil {
			t.Fatal(err)
		}
		if d.After != f.last {
			t.Errorf("a draft after %d came to an app that has up to %d", d.After, f.last)
			return
		}
		f.draft = ""
		for _, p := range d.Parts {
			f.draft += p.Text
		}
	}
}

func TestWhatASubagentDoesMeanwhileLeavesWhatClaudeIsWriting(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"hi"}`)
	w.poll()
	w.lines(c.ID, apart)
	k.say(c.ID, "and now?")
	delta := func(text string) string {
		return fmt.Sprintf(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":%q}}}`, text)
	}
	inSubagent := `{"type":"assistant","parent_tool_use_id":"a-2","message":{"content":[{"type":"thinking","thinking":"Hm"},{"type":"text","text":"I looked."}]}}`
	before := `?after=0`
	old, whole := &follower{}, &follower{}
	follow := func(f *follower, query string) func(until string) {
		read := k.openStream("/api/chats/" + c.ID + "/events" + query)
		return func(until string) {
			t.Helper()
			read(func(e Event) bool { f.takes(t, e); return f.draft == until })
		}
	}
	readOld, readWhole := follow(old, before), follow(whole, before+"&subagents=1")
	w.lines(c.ID, `{"type":"system","subtype":"init","session_id":"s-desk"},`+delta("Now ")+`,`+inSubagent+`,`+delta("I ")+`,
		{"type":"assistant","parent_tool_use_id":"a-2","message":{"content":[{"type":"tool_use","id":"b-2","name":"Bash","input":{}}]}},`+delta("wr")+`,
		{"type":"system","subtype":"task_notification","tool_use_id":"a-2","status":"completed","summary":"I looked."},`+delta("ite"))
	readOld("Now I write")
	readWhole("Now I write")
	if want := []string{"user", "tool_use", "tool_result", "cost", "turn_end", "user", "tool_use"}; !slices.Equal(old.kinds, want) {
		t.Errorf("an app that does not ask for what subagents write got %v, want %v", old.kinds, want)
	}
	if want := []string{"user", "tool_use", "tool_result", "cost", "turn_end", "user", "thinking", "text", "tool_use", "subagent_end"}; !slices.Equal(whole.kinds, want) {
		t.Errorf("an app that asks for it got %v, want %v", whole.kinds, want)
	}
	// One that joins now, from the start or from the latest event it got, has it too.
	late := &follower{}
	follow(late, before)("Now I write")
	again := &follower{last: old.last}
	follow(again, fmt.Sprintf("?after=%d", old.last))("Now I write")
	if len(again.kinds) != 0 {
		t.Errorf("an app that joins again got %v", again.kinds)
	}
	if got := eventKinds(k.eventsAt(c.ID)); !slices.Equal(got, old.kinds) {
		t.Errorf("asked for its events, the conversation gives %v, and its stream %v", got, old.kinds)
	}

	// The user stops the turn there, and what Claude wrote stays.
	w.lines(c.ID, `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}},{"type":"result","subtype":"error_during_execution","is_error":true}`)
	evs := k.eventsAt(c.ID)
	if i := slices.IndexFunc(evs, func(e chat.Event) bool { return e.Kind == chat.Text }); i < 0 || evs[i].Text != "Now I write" {
		t.Errorf("what Claude was writing is gone: %v", eventKinds(evs))
	}
}

// The turn is answering from before its message is written, which waits for a look at the worktree: the user who stops it
// then stops it.
func TestATurnStoppedAsItStartsStops(t *testing.T) {
	k := setup(t)
	k.pair()
	_, dir := k.shopChats()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"hello"}`)
	k.waitChat(c.ID, "its first turn", turns(1))
	looking, open := chattest.GitGate(t, "add")
	said := make(chan struct{})
	go func() {
		defer close(said)
		k.say(c.ID, "SLOW please")
	}()
	chattest.Eventually(t, "git to look at the worktree", looking)
	stopped := make(chan string)
	go func() {
		_, out := k.do("POST", "/api/chats/"+c.ID+"/interrupt", `{}`)
		stopped <- out
	}()
	select {
	case out := <-stopped:
		t.Errorf("before the message was written, stopping it = %s", out)
		go func() { stopped <- out }()
	case <-time.After(200 * time.Millisecond):
	}
	open()
	<-said
	if out := <-stopped; !strings.Contains(out, "true") {
		t.Errorf("stopping it = %s", out)
	}
	evs := k.waitChat(c.ID, "the turn's end", turns(2))
	if end := evs[len(evs)-1]; end.Stop != chat.StopCancelled {
		t.Errorf("the turn ended %+v", end)
	}
	if in := chattest.Read(t, dir, "stdin"); strings.Index(in, "SLOW please") > strings.Index(in, `"interrupt"`) {
		t.Errorf("the interruption came before the message:\n%s", in)
	}
}
