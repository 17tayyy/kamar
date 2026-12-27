package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/attach"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

func (k *kit) viewOf(id string) chatView {
	k.t.Helper()
	_, out := k.do("GET", "/api/chats", "")
	var cs []chatView
	if err := json.Unmarshal([]byte(out), &cs); err != nil {
		k.t.Fatalf("%v: %s", err, out)
	}
	i := slices.IndexFunc(cs, func(c chatView) bool { return c.ID == id })
	if i < 0 {
		k.t.Fatalf("the list has no %s: %s", id, out)
	}
	return cs[i]
}

func (v chatView) queued() string {
	var out []string
	for _, q := range v.Queue {
		out = append(out, q.Text)
	}
	return strings.Join(out, ",")
}

func (k *kit) say(id, text string) {
	k.t.Helper()
	if code, out := k.do("POST", "/api/chats/"+id+"/messages", fmt.Sprintf(`{"text":%q}`, text)); code != http.StatusAccepted {
		k.t.Fatalf("saying %s = %d %s", text, code, out)
	}
}

func (k *kit) queueDo(id string, item int64, what string) (int, string) {
	k.t.Helper()
	return k.do("POST", fmt.Sprintf("/api/chats/%s/queue/%d/%s", id, item, what), `{}`)
}

// turnsOf are the user's messages and the ends of the turns of a conversation, in order.
func turnsOf(evs []chat.Event) string {
	var out []string
	for _, e := range evs {
		switch e.Kind {
		case chat.User:
			out = append(out, e.Text)
		case chat.TurnEnd:
			out = append(out, e.Stop)
		}
	}
	return strings.Join(out, " ")
}

// slow starts a conversation whose turn goes on until finish, or an interrupt, ends it.
func (k *kit) slow(dir string) store.ClaudeChat {
	k.t.Helper()
	c := k.newChat(`{"where":"server","text":"SLOW"}`)
	chattest.Eventually(k.t, "its turn", func() bool { return strings.Contains(chattest.Read(k.t, dir, "stdin"), "SLOW") })
	// Claude Code names its session as the turn starts: a test that sets another waits for that one first.
	chattest.Eventually(k.t, "its session", func() bool {
		got, err := k.s.Store.GetChat(c.ID)
		return err == nil && got.Session != ""
	})
	return c
}

func (k *kit) finish(id string) {
	k.t.Helper()
	if err := k.s.chatHost().Write(id, agent.UserLine("go on")); err != nil {
		k.t.Fatal(err)
	}
}

func TestWhatTheUserSaysInTheMiddleOfATurnGoesOnceItEnds(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.slow(dir)
	k.say(c.ID, "one")
	k.say(c.ID, "two")
	k.say(c.ID, "three")
	v := k.viewOf(c.ID)
	if v.queued() != "one,two,three" || v.State != store.ChatAnswering || v.Provider != "claude" {
		t.Fatalf("in the middle of the turn the list has %+v", v)
	}
	if got := chattest.Read(t, dir, "stdin"); strings.Contains(got, "one") {
		t.Errorf("claude read a message in the middle of the turn:\n%s", got)
	}
	if code, out := k.queueDo(c.ID, v.Queue[1].ID, "remove"); code != http.StatusOK || strings.Contains(out, `"two"`) {
		t.Errorf("taking two out = %d %s", code, out)
	}
	if code, out := k.queueDo(c.ID, v.Queue[1].ID, "remove"); code != http.StatusConflict || !strings.Contains(out, `"not_queued"`) {
		t.Errorf("taking it out twice = %d %s", code, out)
	}
	k.finish(c.ID)
	evs := k.waitChat(c.ID, "the three turns", turns(3))
	if got := turnsOf(evs); got != "SLOW end_turn one end_turn three end_turn" {
		t.Errorf("the conversation went %s", got)
	}
	if v := k.viewOf(c.ID); len(v.Queue) != 0 || strings.Contains(chattest.Read(t, dir, "stdin"), "two") {
		t.Errorf("after the turns, the queue has %q", v.queued())
	}
}

func TestAQueuedMessageSentNowCutsTheTurn(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.slow(dir)
	k.say(c.ID, "later")
	k.say(c.ID, "urgent")
	q := k.viewOf(c.ID).Queue
	if code, out := k.queueDo(c.ID, q[1].ID, "send"); code != http.StatusAccepted {
		t.Fatalf("sending it now = %d %s", code, out)
	}
	evs := k.waitChat(c.ID, "the turns", turns(3))
	if got := turnsOf(evs); got != "SLOW cancelled urgent end_turn later end_turn" {
		t.Errorf("the conversation went %s", got)
	}
	if code, out := k.queueDo(c.ID, q[1].ID, "send"); code != http.StatusConflict || !strings.Contains(out, `"not_queued"`) {
		t.Errorf("sending it twice = %d %s", code, out)
	}
}

func TestATurnTheUserStopsHoldsTheQueueUntilTheySaySomethingMore(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.slow(dir)
	k.say(c.ID, "then this")
	k.say(c.ID, "and that")
	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/interrupt", `{}`); code != http.StatusAccepted {
		t.Fatal(code)
	}
	k.waitChat(c.ID, "the stopped turn", turns(1))
	k.s.goOnWithQueues()
	v := k.viewOf(c.ID)
	if v.State != store.ChatIdle || !v.QueueHeld || v.queued() != "then this,and that" {
		t.Fatalf("after the stop, the list has %+v", v)
	}
	if code, out := k.queueDo(c.ID, v.Queue[1].ID, "send"); code != http.StatusAccepted {
		t.Fatalf("sending one of them, in no turn = %d %s", code, out)
	}
	evs := k.waitChat(c.ID, "the turns", turns(3))
	if got := turnsOf(evs); got != "SLOW cancelled and that end_turn then this end_turn" {
		t.Errorf("the conversation went %s", got)
	}
	if k.viewOf(c.ID).QueueHeld {
		t.Error("its queue is still held")
	}
}

func TestAConversationThatBreaksKeepsItsQueue(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.slow(dir)
	k.say(c.ID, "CRASH")
	k.say(c.ID, "hi")
	k.finish(c.ID)
	k.waitChat(c.ID, "the crash", func(c store.ClaudeChat, evs []chat.Event) bool {
		return c.State == store.ChatIdle && slices.ContainsFunc(evs, func(e chat.Event) bool { return e.Code == chat.NoticeEnded })
	})
	if v := k.viewOf(c.ID); v.queued() != "hi" || !v.QueueHeld {
		t.Fatalf("after the crash, the list has %+v", v)
	}
	k.say(c.ID, "again")
	evs := k.waitChat(c.ID, "the turns", turns(3))
	if got := turnsOf(evs); got != "SLOW end_turn CRASH again end_turn hi end_turn" {
		t.Errorf("the conversation went %s", got)
	}
	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/close", `{}`); code != http.StatusOK {
		t.Fatal(code)
	}
}

func TestAQueueWithNoRoomToGoOnGoesOnceThereIs(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c, err := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(chat.Message{Text: "read it", Files: []attach.Attachment{{Name: "todo.txt", Data: []byte("do it")}}})
	k.s.Store.QueueChat(c.ID, "read it", json.RawMessage(`[{"name":"todo.txt","size":5}]`), data)
	slots := func(n int) {
		k.s.Config.Update(func(c *config.Config) error {
			c.Chat.ServerSlots = n
			return nil
		})
	}
	slots(-1)
	k.s.goOnWithQueues()
	if v := k.viewOf(c.ID); v.queued() != "read it" || v.QueueHeld || len(k.chatEventsOf(c.ID)) != 0 {
		t.Fatalf("with no room, the list has %+v", v)
	}
	slots(1)
	k.s.goOnWithQueues()
	evs := k.waitChat(c.ID, "its turn", turns(1))
	if len(evs[0].Files) != 1 || evs[0].Files[0].Name != "todo.txt" || !strings.Contains(chattest.Read(t, dir, "stdin"), "todo.txt") {
		t.Errorf("its file did not go: %+v", evs[0])
	}
}

func TestTheAppsHearWhereEachConversationStands(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	t.Setenv("HOME", t.TempDir())
	c := k.newChat(`{"where":"server"}`)
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	feed, stopFeed := k.s.feed(c.ID).Subscribe()
	defer stopFeed()
	k.say(c.ID, "ASK")
	k.waitChat(c.ID, "the permission", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State == store.ChatWaiting })
	k.say(c.ID, "meanwhile")
	if v := k.viewOf(c.ID); v.State != store.ChatWaiting || v.queued() != "meanwhile" {
		t.Errorf("while it waits for the user, the list has %+v", v)
	}
	item := k.viewOf(c.ID).Queue[0].ID
	k.queueDo(c.ID, item, "remove")
	k.do("POST", "/api/chats/"+c.ID+"/permissions/p-1", `{"decision":"allow"}`)
	k.waitChat(c.ID, "the turn", turns(1))
	k.do("POST", "/api/chats/"+c.ID+"/close", `{}`)
	want := []string{"answering", "waiting", "waiting", "waiting", "answering", "idle", "closed"}
	var told, fed []string
	for len(told) < len(want) {
		select {
		case e := <-events:
			if data, ok := e.Data.(map[string]any); ok && e.Type == "changed" && data["chat"] == c.ID {
				told = append(told, string(data["state"].(store.ChatState)))
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the apps were told %v, and nothing more", told)
		}
	}
	for len(feed) > 0 {
		if v, ok := (<-feed).Data.(chatView); ok {
			fed = append(fed, string(v.State))
		}
	}
	if !slices.Equal(told, want) || !slices.Equal(slices.Compact(fed), slices.Compact(slices.Clone(want))) {
		t.Errorf("the apps were told %v, and its stream %v, want %v", told, fed, want)
	}
}

func TestTheQueueOfAConversationOnAComputer(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	w := k.worker("desk", 1)
	c := k.newChat(`{"text":"first"}`)
	w.poll()
	k.say(c.ID, "second")
	if cmds := w.poll(c.ID); len(cmds) != 0 {
		t.Fatalf("in the middle of the turn the computer got %+v", cmds)
	}
	w.do("POST", "/api/worker/chats/"+c.ID+"/lines", `{"lines":[{"type":"result","subtype":"success"}]}`)
	var cmds []store.ChatCommand
	chattest.Eventually(t, "the next message", func() bool { cmds = w.poll(c.ID); return len(cmds) > 0 })
	if len(cmds) != 1 || !strings.Contains(string(cmds[0].Data), "second") {
		t.Errorf("after the turn the computer got %+v", cmds)
	}
	k.say(c.ID, "third")
	k.s.checkChats(time.Now().Add(2 * store.MachineGone))
	code, body := k.do("POST", "/api/chats/"+c.ID+"/continue", `{}`)
	var n store.ClaudeChat
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &n) != nil {
		t.Fatalf("continue = %d %s", code, body)
	}
	evs := k.waitChat(n.ID, "what waited, on the server", turns(2))
	if got := turnsOf(evs); !strings.HasSuffix(got, "end_turn third end_turn") || k.viewOf(c.ID).queued() != "" {
		t.Errorf("the conversation that goes on went %s", got)
	}
}

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	for _, args := range [][]string{{"init", "-q", "-b", "main", dir}, {"-C", dir, "commit", "-q", "--allow-empty", "-m", "first"}, {"-C", dir, "branch", "next"}} {
		if out, err := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return dir
}

// worktreeGone waits for the worktree of the conversation id to go, and for git to be done with its repository: its
// branch goes after its folder, and a test that ended in between would remove the repository under git.
func (k *kit) worktreeGone(id, what string) {
	k.t.Helper()
	chattest.Eventually(k.t, what, func() bool {
		_, err := os.Stat(filepath.Join(k.s.Data, "chats", id))
		return os.IsNotExist(err) && !k.chatState(id).Running && k.s.countTidies(id, 0) == 0
	})
}

func TestAConversationInAWorktreeOfItsOwnAndWhatArchivingItLeaves(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	repo := gitRepo(t)
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: repo})
		return nil
	})
	for body, want := range map[string]string{
		`{"where":"server","worktree":true}`:                                  "say which in repo",
		`{"where":"server","repo":"shop","base":"next"}`:                      "ask for one with worktree",
		`{"where":"server","repo":"shop","worktree":true,"base":"--force"}`:   "no name of a branch",
		`{"where":"server","repo":"shop","worktree":true,"base":"elsewhere"}`: `"no_branch"`,
		`{"where":"server","provider":"nobody"}`:                              "the provider of a conversation is claude, or one of codex, gemini, opencode",
	} {
		if code, out := k.do("POST", "/api/chats", body); code != http.StatusBadRequest || !strings.Contains(out, want) {
			t.Errorf("%s = %d %s", body, code, out)
		}
	}
	if cs, _ := k.s.Store.Chats(10); len(cs) != 0 {
		t.Fatalf("a conversation that could not start was kept: %+v", cs)
	}

	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"base":"next","text":"hi"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	at := filepath.Join(k.s.Data, "chats", c.ID)
	if pwd := strings.TrimSpace(chattest.Read(t, dir, "pwd")); pwd != at {
		t.Errorf("it ran in %s, not in its worktree %s", pwd, at)
	}
	if v := k.viewOf(c.ID); !v.Worktree || v.Base != "next" || v.Branch != "kamar/chat-"+c.ID {
		t.Errorf("the list has %+v", v)
	}
	archive := func(archived bool) {
		t.Helper()
		if code, out := k.do("POST", "/api/chats/"+c.ID+"/archive", fmt.Sprintf(`{"archived":%v}`, archived)); code != http.StatusOK {
			t.Fatalf("archiving = %d %s", code, out)
		}
	}
	there := func() bool { _, err := os.Stat(at); return err == nil }

	os.WriteFile(filepath.Join(at, "draft.txt"), []byte("mine"), 0o644)
	archive(true)
	evs := k.waitChat(c.ID, "the notice of what it holds", func(c store.ClaudeChat, evs []chat.Event) bool {
		return c.WorktreeLeft != nil && evs[len(evs)-1].Kind == chat.Notice
	})
	last := evs[len(evs)-1]
	if last.Code != chat.NoticeWorktreeKept || last.Worktree == nil || last.Worktree.Files != 1 || last.Text == "" || !there() {
		t.Errorf("archived with a change, it says %+v, and its worktree is there: %v", last, there())
	}
	_, out := k.do("GET", "/api/chats?archived=1", "")
	if !strings.Contains(out, `"worktree_left":{`) || strings.Contains(out, `"failed":true`) {
		t.Errorf("the archived ones = %s", out)
	}

	archive(false)
	if k.chatState(c.ID).WorktreeLeft != nil {
		t.Error("back in the list, it still says what its worktree holds")
	}
	os.Remove(filepath.Join(at, "draft.txt"))
	archive(true)
	k.worktreeGone(c.ID, "its worktree to go")
	if c := k.chatState(c.ID); c.State != store.ChatIdle || c.WorktreeLeft != nil {
		t.Errorf("archived with nothing of the user's: %+v", c)
	}

	archive(false)
	k.say(c.ID, "SLOW")
	chattest.Eventually(t, "its turn", func() bool { return strings.Contains(chattest.Read(t, dir, "stdin"), "SLOW") })
	if !there() {
		t.Error("going on, it has no worktree")
	}
	archive(true)
	if !there() {
		t.Error("archived in the middle of a turn, its worktree went")
	}
	k.finish(c.ID)
	k.worktreeGone(c.ID, "its worktree to go once the turn ends")
}

func TestAWorktreeNeedsAKamarWorkerThatTakesIt(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 2)
	w.poll()
	code, out := k.do("POST", "/api/chats", `{"where":"desk","repo":"api","worktree":true}`)
	if code != http.StatusConflict || !strings.Contains(out, `"old_worker"`) {
		t.Errorf("with an older kamar worker = %d %s", code, out)
	}
	w.do("POST", "/api/worker/chats/poll", `{"running":[],"takes":["say","worktree"]}`)
	c := k.newChat(`{"where":"desk","repo":"api","worktree":true,"base":"next"}`)
	cmds := w.poll()
	var spec chat.Spec
	if len(cmds) != 1 || json.Unmarshal(cmds[0].Data, &spec) != nil || !spec.Worktree || spec.Base != "next" {
		t.Fatalf("the computer got %+v", cmds)
	}
	k.do("POST", "/api/chats/"+c.ID+"/archive", `{"archived":true}`)
	if cmds = w.poll(c.ID); len(cmds) != 0 {
		t.Errorf("archiving it, an older kamar worker, which would drop it, got %+v", cmds)
	}
	updated := func() []store.ChatCommand {
		t.Helper()
		code, out := w.do("POST", "/api/worker/chats/poll", fmt.Sprintf(`{"running":[%q],"takes":["say","worktree"]}`, c.ID))
		var got struct{ Commands []store.ChatCommand }
		if code != http.StatusOK || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("poll = %d %s", code, out)
		}
		return got.Commands
	}
	k.do("POST", "/api/chats/"+c.ID+"/archive", `{"archived":false}`)
	if cmds = updated(); len(cmds) != 0 {
		t.Errorf("back in the list before the computer took it, it got %+v", cmds)
	}
	k.do("POST", "/api/chats/"+c.ID+"/archive", `{"archived":true}`)
	w.poll(c.ID)
	if cmds = updated(); len(cmds) != 1 || cmds[0].Kind != "tidy" || !strings.Contains(string(cmds[0].Data), "/code/api") {
		t.Errorf("once it updated kamar, the computer got %+v", cmds)
	}
	if cmds = updated(); len(cmds) != 0 {
		t.Errorf("it got it twice: %+v", cmds)
	}
	w.do("POST", "/api/worker/chats/"+c.ID+"/lines", `{"lines":[{"type":"kamar_worktree","worktree":{"dir":"/w","branch":"b","commits":2}}]}`)
	if got := k.chatState(c.ID); !strings.Contains(string(got.WorktreeLeft), `"commits":2`) {
		t.Errorf("what the computer said its worktree holds = %s", got.WorktreeLeft)
	}
}

func TestAConversationWithAnotherAgentNeedsAKamarWorkerThatTalksWithIt(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 2)
	w.do("POST", "/api/worker/chats/poll", `{"running":[],"takes":["say","worktree"]}`)
	code, out := k.do("POST", "/api/chats", `{"where":"desk","provider":"codex"}`)
	if code != http.StatusConflict || !strings.Contains(out, `"old_worker"`) || !strings.Contains(out, "codex") {
		t.Errorf("with an older kamar worker = %d %s", code, out)
	}
	w.do("POST", "/api/worker/chats/poll", `{"running":[],"takes":["say","worktree","acp"]}`)
	c := k.newChat(`{"where":"desk","provider":"codex"}`)
	cmds := w.poll()
	var spec chat.Spec
	if len(cmds) != 1 || json.Unmarshal(cmds[0].Data, &spec) != nil || spec.Provider != "codex" {
		t.Fatalf("the computer got %+v", cmds)
	}
	if got := k.chatState(c.ID); got.Provider != "codex" {
		t.Errorf("the conversation's provider is %q", got.Provider)
	}
	if code, out := k.do("GET", "/api/chats/models?provider=codex", ""); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
		t.Errorf("before the agent said its models = %d %s", code, out)
	}
	// The server's Codex, which a new conversation would not go to, offers others.
	if err := k.s.Store.SetFlag(modelsFlag("", "codex"), `[{"id":"server-only"}]`); err != nil {
		t.Fatal(err)
	}
	w.do("POST", "/api/worker/chats/"+c.ID+"/lines", `{"lines":[{"type":"kamar_models","models":[{"id":"gpt-5-codex","name":"GPT-5 Codex"},{"id":"o3"}]}]}`)
	if code, out := k.do("GET", "/api/chats/models?provider=codex", ""); code != http.StatusOK || strings.TrimSpace(out) != `[{"id":"gpt-5-codex","name":"GPT-5 Codex"},{"id":"o3"}]` {
		t.Errorf("the models the agent said = %d %s", code, out)
	}
	if code, _ := k.do("GET", "/api/chats/models?provider=claude", ""); code != http.StatusBadRequest {
		t.Errorf("the models of Claude Code through the agents' = %d", code)
	}
	// Claude Code's commands and skills are not Codex's.
	if err := k.s.Store.SetFlag(commandsFlag("desk", ""), `[{"name":"compact"}]`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/chats/commands?chat=" + c.ID, "/api/chats/commands?provider=codex"} {
		if code, out := k.do("GET", path, ""); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
			t.Errorf("%s = %d %s", path, code, out)
		}
	}
	if code, out := k.do("GET", "/api/chats/commands?provider=claude", ""); code != http.StatusOK || !strings.Contains(out, "compact") {
		t.Errorf("Claude Code's commands = %d %s", code, out)
	}
}

// What the user says while the Claude Code of an archived conversation ends with its worktree is neither refused nor
// lost: it waits in the queue and goes, in the same session, once that is over.
func TestWhatTheUserSaysWhileAnArchivedConversationEndsGoesOnceItHas(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	chattest.SlowToEnd(t, dir)
	repo := gitRepo(t)
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: repo})
		return nil
	})
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"hi"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	if err := k.s.Store.HoldChatQueue(c.ID, true); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(chat.Message{Text: "later"})
	k.s.Store.QueueChat(c.ID, "later", nil, data)
	k.do("POST", "/api/chats/"+c.ID+"/archive", `{"archived":true}`)
	ended := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	chattest.Eventually(t, "its Claude Code to be ending", func() bool { return ended("ending") })
	k.say(c.ID, "one")
	k.say(c.ID, "two")
	k.s.goOnWithQueues()
	var v chatView
	_, out := k.do("GET", "/api/chats/"+c.ID, "")
	if err := json.Unmarshal([]byte(out), &struct{ Chat *chatView }{&v}); err != nil || v.queued() != "one,later,two" || v.State != store.ChatIdle || v.QueueHeld {
		t.Errorf("while it ends, the conversation is %+v, %v", v, err)
	}
	os.WriteFile(filepath.Join(dir, "end"), nil, 0o644)
	evs := k.waitChat(c.ID, "the turns of what was said", turns(4))
	if got := turnsOf(evs); got != "hi end_turn one end_turn later end_turn two end_turn" || slices.Contains(eventKinds(evs), chat.Notice) {
		t.Errorf("the conversation went %s: %v", got, eventKinds(evs))
	}
	if runs := chattest.Runs(t, dir); len(runs) != 2 || !slices.Contains(runs[1], "--resume") {
		t.Errorf("its Claude Code ran %v", runs)
	}
	k.worktreeGone(c.ID, "its worktree to go after them")
}

func TestWhatTheUserSaysTakesBackAnOrderToTidyItsComputerHasYetToTake(t *testing.T) {
	k := setup(t)
	k.pair()
	w := k.worker("desk", 2)
	poll := func(running string) (kinds []string) {
		t.Helper()
		_, out := w.do("POST", "/api/worker/chats/poll", `{"running":[`+running+`],"takes":["say","worktree"]}`)
		var got struct{ Commands []store.ChatCommand }
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("poll: %v: %s", err, out)
		}
		for _, c := range got.Commands {
			kinds = append(kinds, c.Kind)
		}
		return kinds
	}
	poll("")
	c := k.newChat(`{"where":"desk","repo":"api","worktree":true}`)
	id := fmt.Sprintf("%q", c.ID)
	poll(id)
	lines := func(lines string) {
		t.Helper()
		if code, out := w.do("POST", "/api/worker/chats/"+c.ID+"/lines", `{"lines":[`+lines+`]}`); code >= 300 {
			t.Fatalf("lines = %d %s", code, out)
		}
	}
	k.do("POST", "/api/chats/"+c.ID+"/archive", `{"archived":true}`)
	k.say(c.ID, "one")
	if got := poll(id); !slices.Equal(got, []string{"write"}) {
		t.Errorf("with the order not taken yet, the computer got %v", got)
	}
	lines(`{"type":"result","subtype":"success"}`)
	if got := poll(id); !slices.Equal(got, []string{"tidy"}) {
		t.Errorf("once the turn ended, the computer got %v", got)
	}
	k.say(c.ID, "two")
	if got := poll(id); len(got) != 0 {
		t.Errorf("while it tidies the worktree, the computer got %v", got)
	}
	lines(`{"type":"kamar_tidied"}`)
	var got []string
	chattest.Eventually(t, "what was said meanwhile", func() bool { got = append(got, poll(id)...); return len(got) > 0 })
	if !slices.Equal(got, []string{"write"}) {
		t.Errorf("once that was over, the computer got %v", got)
	}
}

func TestATurnClaudeCodeStartsByItselfIsOneAsAnyOther(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.newChat(`{"where":"server","text":"BACKGROUND"}`)
	k.waitChat(c.ID, "its first turn", func(c store.ClaudeChat, evs []chat.Event) bool { return turns(1)(c, evs) && c.State == store.ChatIdle })
	os.WriteFile(filepath.Join(dir, "wake"), nil, 0o644)
	k.waitChat(c.ID, "the turn it starts", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State == store.ChatAnswering })
	k.say(c.ID, "meanwhile")
	if v := k.viewOf(c.ID); v.queued() != "meanwhile" || v.State != store.ChatAnswering {
		t.Errorf("in the turn it started, the list has %+v", v)
	}
	k.finish(c.ID)
	evs := k.waitChat(c.ID, "the turns", turns(3))
	if got := turnsOf(evs); got != "BACKGROUND end_turn end_turn meanwhile end_turn" {
		t.Errorf("the conversation went %s", got)
	}
}

func TestStoppingATurnAlsoHoldsWhatTheUserHadAskedToSendNow(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := k.chats()
	c := k.slow(dir)
	k.say(c.ID, "SLOW again")
	k.say(c.ID, "urgent")
	q := k.viewOf(c.ID).Queue
	for _, i := range []int{1, 0} {
		if err := k.s.Store.SetQueuedNow(c.ID, q[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/interrupt", `{}`); code != http.StatusAccepted {
		t.Fatalf("stopping it = %d %s", code, out)
	}
	k.waitChat(c.ID, "the stopped turn", func(c store.ClaudeChat, evs []chat.Event) bool { return turns(1)(c, evs) && c.State == store.ChatIdle })
	if v := k.viewOf(c.ID); v.queued() != "SLOW again,urgent" || !v.QueueHeld || v.Queue[0].Now || v.Queue[1].Now {
		t.Errorf("after the stop, the list has %+v", v)
	}
}

// shopChats is a server whose repository shop is the folder it returns, and the claude its conversations run.
func (k *kit) shopChats() (repo, dir string) {
	k.t.Helper()
	repo = gitRepo(k.t)
	dir = k.chats()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: repo})
		return nil
	})
	return repo, dir
}

func branchesOf(t *testing.T, repo string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "branch", "--list", "kamar/*", "--format=%(refname:short)").CombinedOutput()
	if err != nil {
		t.Fatalf("git branch: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestAServerThatStoppedBeforeItTidiedAWorktreeDoesItAsItStarts(t *testing.T) {
	k := setup(t)
	k.pair()
	repo, _ := k.shopChats()
	ids := map[string]string{}
	for _, what := range []string{"clean", "changed", "said", "listed"} {
		c, err := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto", Repo: repo, Worktree: true})
		if err != nil {
			t.Fatal(err)
		}
		ids[what] = c.ID
		at, err := chat.Dir(k.s.Data, c.ID, chat.Spec{Repo: repo, Worktree: true})
		if err != nil {
			t.Fatal(err)
		}
		if what == "changed" || what == "said" {
			os.WriteFile(filepath.Join(at, "draft.txt"), []byte("mine"), 0o644)
		}
		if what == "said" {
			k.s.Store.SetChatWorktreeLeft(c.ID, json.RawMessage(`{"files":1}`))
		}
		k.s.Store.SetChatArchived(c.ID, what != "listed")
	}
	// The clean one was cut in the middle of a turn.
	k.s.Store.SetChatRunning(ids["clean"], true)
	k.s.Store.SetChatState(ids["clean"], store.ChatAnswering)
	k.s.settleChats()
	k.worktreeGone(ids["clean"], "the worktree of the one cut to go")
	evs := k.waitChat(ids["changed"], "what the changed one holds", func(c store.ClaudeChat, evs []chat.Event) bool { return c.WorktreeLeft != nil && len(evs) > 0 })
	if evs[0].Code != chat.NoticeWorktreeKept {
		t.Errorf("the changed one says %+v", evs)
	}
	chattest.Eventually(t, "git to be done", func() bool { return k.s.countTidies(ids["changed"], 0) == 0 })
	if evs := k.chatEventsOf(ids["said"]); len(evs) != 0 {
		t.Errorf("the one that had said what it holds says it again: %+v", evs)
	}
	for _, what := range []string{"changed", "said", "listed"} {
		if got := branchesOf(t, repo); !strings.Contains(got, ids[what]) {
			t.Errorf("the branch of the %s one went: %s", what, got)
		}
	}
	if got := branchesOf(t, repo); strings.Contains(got, ids["clean"]) {
		t.Errorf("the branch of the clean one stays: %s", got)
	}
}

func TestAServerThatStopsWaitsForTheWorktreesItTidiesAndStartsNoOther(t *testing.T) {
	k := setup(t)
	k.pair()
	repo, _ := k.shopChats()
	var ids []string
	for range 3 {
		c, err := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto", Repo: repo, Worktree: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := chat.Dir(k.s.Data, c.ID, chat.Spec{Repo: repo, Worktree: true}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	archive := func(id string) {
		t.Helper()
		if code, out := k.do("POST", "/api/chats/"+id+"/archive", `{"archived":true}`); code != http.StatusOK {
			t.Fatalf("archiving it = %d %s", code, out)
		}
	}
	there := func(id string) bool {
		_, err := os.Stat(filepath.Join(k.s.Data, "chats", id))
		return err == nil || strings.Contains(branchesOf(t, repo), id)
	}
	// The answers do not wait for the worktrees of one archived and one closed to go; kamar's server, once it stops,
	// does, before it is gone.
	archive(ids[0])
	if code, out := k.do("POST", "/api/chats/"+ids[1]+"/close", `{}`); code != http.StatusOK {
		t.Fatalf("closing it = %d %s", code, out)
	}
	k.stop()
	k.s.waitChores()
	for _, id := range ids[:2] {
		if there(id) {
			t.Errorf("once kamar's server stopped, the worktree or the branch of %s is still there: %s", id, branchesOf(t, repo))
		}
	}
	// One archived while it stops is left for it to tidy as it starts again.
	archive(ids[2])
	k.s.waitChores()
	if !there(ids[2]) || k.s.countTidies(ids[2], 0) != 0 {
		t.Errorf("one archived while kamar's server stops is tidied, or counted as tidied, there: %s", branchesOf(t, repo))
	}
}

func TestAConversationThatCannotStartLeavesNoWorktree(t *testing.T) {
	k := setup(t)
	k.pair()
	repo, dir := k.shopChats()
	from, err := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto", Machine: "desk", Device: "d", Repo: repo, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "claude")); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{"/api/chats": `{"where":"server","repo":"shop","worktree":true,"text":"hi"}`, "/api/chats/" + from.ID + "/continue": `{}`} {
		if code, out := k.do("POST", path, body); code != http.StatusInternalServerError {
			t.Errorf("%s with no claude = %d %s", path, code, out)
		}
	}
	left, _ := filepath.Glob(filepath.Join(k.s.Data, "chats", "*"))
	if cs, _ := k.s.Store.Chats(10); len(left) != 0 || branchesOf(t, repo) != "" || len(cs) != 1 {
		t.Errorf("they left the worktrees %v, the branches %q and %d conversations", left, branchesOf(t, repo), len(cs))
	}
}
