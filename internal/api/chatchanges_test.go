package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

func (k *kit) changesAt(path string) changesView {
	k.t.Helper()
	code, out := k.do("GET", "/api/chats/"+path, "")
	var v changesView
	if code != http.StatusOK || json.Unmarshal([]byte(out), &v) != nil {
		k.t.Fatalf("%s = %d %s", path, code, out)
	}
	return v
}

func filesOf(c chat.Changes) string {
	var out []string
	for _, f := range c.Files {
		s := f.Path + " " + f.Status
		if f.Patch != "" {
			s += " with its diff"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func TestATurnThatChangesFilesAndLaunchesASubagentSaysBoth(t *testing.T) {
	k := setup(t)
	k.pair()
	k.shopChats()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"DELEGATE it"}`)
	evs := k.waitChat(c.ID, "its turn", turns(1))
	if want := []string{"user", "tool_use", "tool_use", "tool_result", "text", "tool_result", "text", "files_changed", "cost", "turn_end"}; !slices.Equal(eventKinds(evs), want) {
		t.Fatalf("events = %v", eventKinds(evs))
	}
	if evs[1].Subagent == nil || evs[1].Parent != "" || evs[2].Parent != "a-1" || evs[4].Parent != "a-1" || evs[5].Parent != "" || evs[6].Parent != "" {
		t.Errorf("the subagent's steps are not under its call: %+v", evs)
	}
	said := evs[7]
	if said.Changes == nil || filesOf(*said.Changes) != "plan.txt added, sub.txt added" || said.Changes.Additions != 2 {
		t.Fatalf("its thread says it changed %+v", said.Changes)
	}
	turn := k.changesAt(c.ID + "/changes/" + strconv.FormatInt(said.Seq, 10))
	if got := filesOf(turn.Changes); got != "plan.txt added with its diff, sub.txt added with its diff" || turn.At == nil || turn.Fold == 0 {
		t.Errorf("the turn changed %s: %+v", got, turn)
	}

	k.say(c.ID, "DELEGATE more")
	evs = k.waitChat(c.ID, "the second turn", turns(2))
	i := slices.IndexFunc(evs[8:], func(e chat.Event) bool { return e.Kind == chat.FilesChanged }) + 8
	if got := filesOf(k.changesAt(c.ID + "/changes/" + strconv.FormatInt(evs[i].Seq, 10)).Changes); got != "plan.txt modified with its diff" {
		t.Errorf("the second turn changed %s", got)
	}
	whole := k.changesAt(c.ID + "/changes")
	if got := filesOf(whole.Changes); got != "plan.txt added with its diff, sub.txt added with its diff" || whole.Base != "main" || whole.Additions != 3 {
		t.Errorf("the conversation changed %s: %+v", got, whole.Changes)
	}
	k.say(c.ID, "hello")
	evs = k.waitChat(c.ID, "a turn that changes nothing", turns(3))
	if n := len(slices.DeleteFunc(evs, func(e chat.Event) bool { return e.Kind != chat.FilesChanged })); n != 2 {
		t.Errorf("after a turn that changes nothing, its thread says %d turns changed files", n)
	}

	for path, want := range map[string]int{c.ID + "/changes/1": http.StatusNotFound, c.ID + "/changes/x": http.StatusBadRequest, "nope/changes": http.StatusNotFound} {
		if code, out := k.do("GET", "/api/chats/"+path, ""); code != want {
			t.Errorf("%s = %d %s", path, code, out)
		}
	}
}

func TestAConversationKamarKnowsNoChangesOfSaysSo(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	t.Setenv("HOME", t.TempDir())
	c := k.newChat(`{"where":"server","text":"DELEGATE it"}`)
	evs := k.waitChat(c.ID, "its turn", turns(1))
	if slices.Contains(eventKinds(evs), chat.FilesChanged) {
		t.Errorf("with no worktree its thread says what it changed: %v", eventKinds(evs))
	}
	if v := k.changesAt(c.ID + "/changes"); v.At != nil || v.Files == nil || len(v.Files) != 0 {
		t.Errorf("its changes = %+v", v)
	}
}

// What Claude was writing as it broke stays in the thread, before what the turn changed.
func TestATurnThatBreaksKeepsWhatItWroteAndChanged(t *testing.T) {
	k := setup(t)
	k.pair()
	_, dir := k.shopChats()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"SLOW"}`)
	chattest.Eventually(t, "the turn", func() bool { return strings.Contains(chattest.Read(t, dir, "stdin"), "SLOW") })
	k.waitChat(c.ID, "what it writes", func(store.ClaudeChat, []chat.Event) bool {
		k.s.drafts.mu.Lock()
		defer k.s.drafts.mu.Unlock()
		d := k.s.drafts.of[c.ID]
		return d != nil && len(d.Parts) > 0
	})
	if err := os.WriteFile(filepath.Join(k.s.Data, "chats", c.ID, "half.txt"), []byte("half\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(chattest.Read(t, dir, "pids")))
	if err != nil {
		t.Fatal(err)
	}
	claude, _ := os.FindProcess(pid)
	_ = claude.Kill()
	evs := k.waitChat(c.ID, "its end", func(c store.ClaudeChat, evs []chat.Event) bool { return c.State == store.ChatIdle })
	if want := []string{"user", "text", "files_changed", "notice"}; !slices.Equal(eventKinds(evs), want) {
		t.Fatalf("its thread = %v, want %v", eventKinds(evs), want)
	}
	if evs[1].Text != "Working" || filesOf(*evs[2].Changes) != "half.txt added" {
		t.Errorf("it wrote %q and changed %s", evs[1].Text, filesOf(*evs[2].Changes))
	}
}

func TestWhatAConversationChangesOnAComputerComesWithItsLines(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"hi"}`)
	w.poll()
	lines := `{"lines":[{"type":"system","subtype":"init","session_id":"s-desk"},
		{"type":"kamar_changes","turn":{"files":[{"path":"a.go","status":"modified","additions":1,"deletions":2,"patch":"@@ -1 +1 @@"}],"additions":1,"deletions":2},
			"chat":{"files":[{"path":"a.go","status":"modified","additions":1,"deletions":2,"patch":"@@ -1 +1 @@"},{"path":"b.go","status":"added","additions":4,"deletions":0}],"additions":5,"deletions":2,"base":"next"}},
		{"type":"result","subtype":"success"}]}`
	if code, body := w.do("POST", "/api/worker/chats/"+c.ID+"/lines", lines); code != http.StatusOK {
		t.Fatalf("lines = %d %s", code, body)
	}
	evs := k.waitChat(c.ID, "the turn", turns(1))
	if evs[1].Kind != chat.FilesChanged || filesOf(*evs[1].Changes) != "a.go modified" {
		t.Fatalf("events = %+v", evs)
	}
	if got := k.changesAt(c.ID + "/changes/2"); filesOf(got.Changes) != "a.go modified with its diff" || got.Deletions != 2 {
		t.Errorf("the turn changed %+v", got)
	}
	if got := k.changesAt(c.ID + "/changes"); filesOf(got.Changes) != "a.go modified with its diff, b.go added" || got.Base != "next" {
		t.Errorf("the conversation changed %+v", got)
	}
}

func TestAConversationSaysWhatItsWorktreeCouldNotTell(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"hi"}`)
	w.poll()
	unread := `{"files":[],"additions":0,"deletions":0,"unread":true}`
	end := `{"type":"result","subtype":"success"}`
	w.lines(c.ID, `{"type":"kamar_changes","turn":`+unread+`,"chat":`+unread+`},`+end)
	evs := k.waitChat(c.ID, "the turn", turns(1))
	if evs[1].Kind != chat.FilesChanged || !evs[1].Changes.Unread {
		t.Errorf("its thread says %+v", evs)
	}
	if v := k.changesAt(c.ID + "/changes"); !v.Unread || v.At == nil || len(v.Files) != 0 {
		t.Errorf("the conversation changed %+v", v)
	}
	some := `{"files":[{"path":"a.go","status":"added","additions":1,"deletions":0,"patch":"@@ -0,0 +1 @@"}],"additions":1,"deletions":0,"more":7}`
	k.say(c.ID, "more")
	w.lines(c.ID, `{"type":"kamar_changes","turn":`+some+`,"chat":`+some+`},`+end)
	evs = k.waitChat(c.ID, "the second turn", turns(2))
	if said := evs[len(evs)-3].Changes; said == nil || said.More != 7 || said.Unread {
		t.Errorf("its thread says %+v", said)
	}
	known := k.changesAt(c.ID + "/changes")
	if known.More != 7 || known.Unread {
		t.Errorf("the conversation changed %+v", known)
	}
	k.say(c.ID, "and more")
	w.lines(c.ID, `{"type":"kamar_changes","turn":`+unread+`,"chat":`+unread+`},`+end)
	k.waitChat(c.ID, "the third turn", turns(3))
	if v := k.changesAt(c.ID + "/changes"); !v.Unread || filesOf(v.Changes) != "a.go added with its diff" || !v.At.Equal(*known.At) {
		t.Errorf("what was known of it is gone: %+v", v)
	}
}

func TestAConversationListsTheTasksItMade(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	t.Setenv("HOME", t.TempDir())
	c := k.newChat(`{"where":"server","text":"hi"}`)
	other := k.newChat(`{"where":"server"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	add := func(session, task string) string {
		t.Helper()
		args, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "add_task", "arguments": map[string]string{"repo": k.s.Config.Get().Repos[0].Source, "task": task}}})
		code, out := k.do("POST", "/api/mcp", string(args), mcp.SessionHeader, session)
		if code != http.StatusOK || strings.Contains(out, `"isError":true`) {
			t.Fatalf("add_task = %d %s", code, out)
		}
		ts, _ := k.s.Store.List(1)
		return ts[0].ID
	}
	first := add(k.chatState(c.ID).Session, "Add a pager")
	add("another-session", "Somebody else's")
	second := add(k.chatState(c.ID).Session, "Test the pager")

	listed := func(id string) []string {
		t.Helper()
		code, out := k.do("GET", "/api/chats/"+id+"/tasks", "")
		var ts []struct{ ID, Chat string }
		if code != http.StatusOK || json.Unmarshal([]byte(out), &ts) != nil {
			t.Fatalf("its tasks = %d %s", code, out)
		}
		ids := []string{}
		for _, l := range ts {
			if l.Chat != id {
				t.Errorf("task %s says it is of %q", l.ID, l.Chat)
			}
			ids = append(ids, l.ID)
		}
		return ids
	}
	if got := listed(c.ID); !slices.Equal(got, []string{second, first}) {
		t.Errorf("the conversation lists %v, not %s and %s", got, second, first)
	}
	if got := listed(other.ID); len(got) != 0 {
		t.Errorf("one that made none lists %v", got)
	}
	if code, _ := k.do("GET", "/api/chats/nope/tasks", ""); code != http.StatusNotFound {
		t.Errorf("the tasks of no conversation = %d", code)
	}
}
