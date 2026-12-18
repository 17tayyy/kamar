package chat

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/repo"
)

func kinds(evs []Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Kind)
	}
	return out
}

func TestTheLinesOfClaudeCodeBecomeEvents(t *testing.T) {
	for _, tc := range []struct {
		line  string
		kinds []string
		check func(Read) bool
	}{
		{`{"type":"system","subtype":"init","session_id":"s-1","model":"m-1"}`, nil, func(r Read) bool { return r.SessionID == "s-1" && r.Model == "m-1" }},
		{`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}}`, []string{Delta},
			func(r Read) bool {
				return r.Events[0].Block == Text && r.Events[0].Text == "Hel" && !r.Events[0].Kept()
			}},
		{`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"hm"}}}`, []string{Delta},
			func(r Read) bool { return r.Events[0].Block == Thinking }},
		{`{"type":"stream_event","event":{"type":"message_start"}}`, nil, nil},
		{`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"plan"},{"type":"text","text":"Hi"},{"type":"tool_use","id":"t-1","name":"Bash","input":{"command":"ls"}}]}}`,
			[]string{Thinking, Text, ToolUse}, func(r Read) bool {
				return r.Events[2].Tool == "Bash" && r.Events[2].ToolKind == ToolExecutes && string(r.Events[2].Input) == `{"command":"ls"}`
			}},
		{`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t-1","content":[{"type":"text","text":"a.txt"}],"is_error":true}]}}`,
			[]string{ToolResult}, func(r Read) bool {
				return r.Events[0].Text == "a.txt" && r.Events[0].IsError && r.Events[0].ToolID == "t-1"
			}},
		{`{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, []string{Notice},
			func(r Read) bool { return r.Events[0].Code == NoticeInterrupted }},
		{`{"type":"control_request","request_id":"p-1","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"/x"}}}`,
			[]string{Permission}, func(r Read) bool { return r.Events[0].Request == "p-1" && r.Events[0].Permission.Tool == "Write" }},
		{`{"type":"control_response","response":{"subtype":"success","request_id":"i-1"}}`, nil, nil},
		{`{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0.5,"usage":{"input_tokens":1,"output_tokens":2}}`,
			[]string{Cost, TurnEnd}, func(r Read) bool {
				return r.Events[0].CostUSD == 0.5 && r.Events[0].Tokens.Output == 2 && r.Events[1].Subtype == "success" && r.Events[1].Stop == StopEndTurn
			}},
		{`{"type":"result","subtype":"success","is_error":false,"stop_reason":"max_tokens"}`, []string{Cost, TurnEnd},
			func(r Read) bool { return r.Events[1].Stop == StopMaxTokens }},
		{`{"type":"result","subtype":"error_during_execution","is_error":true,"terminal_reason":"aborted_tools"}`, []string{Cost, TurnEnd},
			func(r Read) bool { return r.Events[1].Stop == StopCancelled }},
		{`{"type":"result","subtype":"error_max_turns","is_error":true}`, []string{Cost, TurnEnd},
			func(r Read) bool { return r.Events[1].Stop == StopMaxRequests }},
		{`{"type":"result","subtype":"success","is_error":true,"result":"API error"}`, []string{Cost, TurnEnd},
			func(r Read) bool { return r.Events[1].Stop == StopFailed && r.Events[1].Text == "API error" }},
		{`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t-1","name":"mcp__tracker__search","input":{}}]}}`, []string{ToolUse},
			func(r Read) bool { return r.Events[0].ToolKind == ToolOther }},
		{`{"type":"kamar_worktree","worktree":{"dir":"/w","files":2}}`, nil, func(r Read) bool { return r.Worktree != nil && r.Worktree.Files == 2 }},
		{`{"type":"system","subtype":"session_title","title":"Fix the login"}`, nil, func(r Read) bool { return r.Title == "Fix the login" }},
		{`not json`, nil, nil},
	} {
		r := ReadLine([]byte(tc.line))
		if !slices.Equal(kinds(r.Events), tc.kinds) || (tc.check != nil && !tc.check(r)) {
			t.Errorf("%s:\n%+v", tc.line, r)
		}
	}
}

// testdata/skill-hook-interrupt.jsonl is what Claude Code 2.1.327 wrote in a conversation with hooks that add context
// on SessionStart, UserPromptSubmit and PostToolUse: a turn that loads a skill, and one the user stopped.
func TestWhatClaudeCodeAddsAsTheUsersIsNoNotice(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "skill-hook-interrupt.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var rd Reader
	var evs []Event
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		for _, e := range rd.Line([]byte(line)).Events {
			if e.Kept() {
				evs = append(evs, e)
			}
		}
	}
	var notices []Event
	var skill string
	var stops []string
	for _, e := range evs {
		switch {
		case e.Kind == TurnEnd:
			stops = append(stops, e.Stop)
		case e.Kind == Notice:
			notices = append(notices, e)
		case e.Kind == ToolUse && e.Tool == SkillTool:
			skill = e.ToolID
		}
		if strings.Contains(e.Text, "hook context") {
			t.Errorf("a hook's context is shown: %+v", e)
		}
	}
	if len(notices) != 1 || notices[0].Code != NoticeInterrupted {
		t.Errorf("notices %+v, want only the interruption", notices)
	}
	if !slices.Equal(stops, []string{StopEndTurn, StopCancelled}) {
		t.Errorf("the turns stopped by %v, want the first at its end and the second by the user", stops)
	}
	i := slices.IndexFunc(evs, func(e Event) bool { return e.Kind == ToolDetail })
	if skill == "" || i < 0 || evs[i].ToolID != skill || !strings.Contains(evs[i].Text, "Base directory for this skill") ||
		!strings.Contains(evs[i].Text, "# Greet") {
		t.Errorf("the skill's instructions do not go with its call %q: %+v", skill, evs)
	}
}

func TestWhatClaudeCodeSaysOfItsOwnCommandsIsReadable(t *testing.T) {
	said := func(content, command string) string {
		return `{"type":"user","isReplay":true,"message":{"role":"user","content":"` + content + `"},"local_command_run":{"command":"` + command + `","args":"haiku"}}`
	}
	var rd Reader
	model := said("<local-command-stdout>Set model to `haiku (claude-haiku-5-5)`</local-command-stdout>", "model")
	if got := rd.Line([]byte(model)).Events; len(got) != 0 {
		t.Errorf("the answer to a change of model is shown: %+v", got)
	}
	got := rd.Line([]byte(said("<local-command-stdout>Nothing to compact</local-command-stdout>", "compact"))).Events
	if len(got) != 1 || got[0].Kind != Notice || got[0].Text != "Nothing to compact" {
		t.Errorf("the output of another command = %+v", got)
	}
}

func TestTheAnswersToAChangeOfModelAreRead(t *testing.T) {
	var rd Reader
	for line, want := range map[string]*Answer{
		`{"type":"control_response","response":{"subtype":"success","request_id":"k-settings","response":{"applied":{"model":"claude-haiku-5-5","effort":"max","advisor":null}}}}`: {Request: "k-settings", Model: "claude-haiku-5-5", Effort: "max"},
		`{"type":"control_response","response":{"subtype":"success","request_id":"k-settings","response":{"applied":{"model":"claude-haiku-5-5","effort":null}}}}`:                 {Request: "k-settings", Model: "claude-haiku-5-5"},
		`{"type":"control_response","response":{"subtype":"error","request_id":"k-model","error":"Model 'nope' not found"}}`:                                                       {Request: "k-model", Refused: "Model 'nope' not found"},
		`{"type":"control_response","response":{"subtype":"success","request_id":"k-model","response":{"model":"claude-haiku-5-5"}}}`:                                              {Request: "k-model"},
	} {
		if got := rd.Line([]byte(line)).Answer; !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n= %+v, want %+v", line, got, want)
		}
	}
}

func TestAddedTextWithoutASkillIsNotShown(t *testing.T) {
	var rd Reader
	for _, line := range []string{
		`{"type":"user","isMeta":true,"message":{"content":[{"type":"text","text":"<system-reminder>x</system-reminder>"}]}}`,
		`{"type":"user","isSynthetic":true,"message":{"content":"some context"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"s-1","name":"Skill","input":{"skill":"a"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"s-1","content":"Unknown skill: a","is_error":true}]}}`,
		`{"type":"user","isSynthetic":true,"message":{"content":[{"type":"text","text":"later context"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"s-2","name":"Skill","input":{"skill":"b"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"s-2","content":"Launching skill: b"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Done."}]}}`,
		`{"type":"user","isMeta":true,"message":{"content":"<system-reminder>y</system-reminder>"}}`,
		`{"type":"result","subtype":"success"}`,
		`{"type":"user","isSynthetic":true,"message":{"content":"next turn's context"}}`,
	} {
		for _, e := range rd.Line([]byte(line)).Events {
			if e.Kind == Notice || e.Kind == ToolDetail {
				t.Errorf("%s gave %+v", line, e)
			}
		}
	}
}

func TestAToolsOutputIsKeptUpToALimit(t *testing.T) {
	big := strings.Repeat("é", maxOutput)
	r := ReadLine([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"` + big + `"}]}}`))
	if got := r.Events[0].Text; len(got) > maxOutput+4 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "éé") {
		t.Errorf("kept %d bytes", len(got))
	}
}

type heard struct {
	mu    sync.Mutex
	lines map[string][]string
	ends  map[string]string
	errs  map[string]error
}

func newHost(t *testing.T) (*Host, *heard, string) {
	bin, dir := chattest.Claude(t)
	hd := &heard{lines: map[string][]string{}, ends: map[string]string{}, errs: map[string]error{}}
	h := &Host{Binary: bin, Data: t.TempDir(),
		OnLine: func(id string, line []byte) {
			hd.mu.Lock()
			defer hd.mu.Unlock()
			hd.lines[id] = append(hd.lines[id], string(line))
		},
		OnEnd: func(id, why string, err error) {
			hd.mu.Lock()
			defer hd.mu.Unlock()
			hd.ends[id], hd.errs[id] = why, err
		}}
	t.Cleanup(h.CloseAll)
	return h, hd, dir
}

func (hd *heard) end(id string) (string, bool) {
	hd.mu.Lock()
	defer hd.mu.Unlock()
	why, ok := hd.ends[id]
	return why, ok
}

func (hd *heard) count(id, sub string) int {
	hd.mu.Lock()
	defer hd.mu.Unlock()
	n := 0
	for _, l := range hd.lines[id] {
		if strings.Contains(l, sub) {
			n++
		}
	}
	return n
}

func TestAHostRunsConversationsInTheFolderAsked(t *testing.T) {
	h, hd, dir := newHost(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	checkout := t.TempDir()
	if err := h.Start("a", Spec{Repo: checkout}); err != nil {
		t.Fatal(err)
	}
	if err := h.Start("a", Spec{}); !errors.Is(err, ErrRunning) {
		t.Errorf("starting it again: %v", err)
	}
	if err := h.Write("a", agent.UserLine("hi")); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "its answer", func() bool { return hd.count("a", `"type":"result"`) == 1 })
	if got := strings.TrimSpace(chattest.Read(t, dir, "pwd")); got != checkout {
		t.Errorf("ran in %s, not the repository's checkout %s", got, checkout)
	}
	if err := h.Start("b", Spec{}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("b", agent.UserLine("hi"))
	chattest.Eventually(t, "b's answer", func() bool { return hd.count("b", `"type":"result"`) == 1 })
	if got := strings.TrimSpace(chattest.Read(t, dir, "pwd")); got != home {
		t.Errorf("a conversation with no repository ran in %s, not the home folder %s", got, home)
	}
	if got := h.Running(); !slices.Equal(got, []string{"a", "b"}) || h.Len() != 2 {
		t.Errorf("running = %v", got)
	}
	h.Close("a")
	if why, ok := hd.end("a"); !ok || why != EndClosed {
		t.Errorf("a ended %q, %v", why, ok)
	}
	if err := h.Write("a", agent.UserLine("hi")); !errors.Is(err, ErrNotRunning) {
		t.Errorf("writing to a closed one: %v", err)
	}
}

func TestAConversationInARepositoryRunsInAWorktreeOfItsOwnFromOriginsTip(t *testing.T) {
	h, hd, dir := newHost(t)
	upstream := t.TempDir()
	commit := func(msg string) {
		t.Helper()
		if out, err := gitIn(upstream, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", msg); err != nil {
			t.Fatalf("git commit: %v: %s", err, out)
		}
	}
	if out, err := gitIn(upstream, "init", "-q", "-b", "main"); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	commit("first")
	source := "file://" + upstream
	head := func(d string) string {
		out, err := gitIn(d, "log", "-1", "--format=%s")
		if err != nil {
			t.Fatalf("git log in %s: %v: %s", d, err, out)
		}
		return strings.TrimSpace(out)
	}
	talk := func(id string) string {
		t.Helper()
		if err := h.Start(id, Spec{Repo: source}); err != nil {
			t.Fatal(err)
		}
		_ = h.Write(id, agent.UserLine("hi"))
		chattest.Eventually(t, id+"'s answer", func() bool { return hd.count(id, `"type":"result"`) >= 1 })
		h.Close(id)
		return strings.TrimSpace(chattest.Read(t, dir, "pwd"))
	}
	a := talk("a")
	clone := repo.CloneDir(h.Data, source)
	if a == clone || a != filepath.Join(h.Data, "chats", "a") || head(a) != "first" {
		t.Fatalf("ran in %s (at %q), not in a worktree of its own of the clone %s", a, head(a), clone)
	}
	if out, _ := gitIn(a, "branch", "--show-current"); strings.TrimSpace(out) != "kamar/chat-a" {
		t.Errorf("its worktree is on %q", out)
	}

	commit("second")
	b := talk("b")
	if b != filepath.Join(h.Data, "chats", "b") || head(b) != "second" {
		t.Errorf("a later conversation ran in %s at %q, not at origin's tip", b, head(b))
	}
	if head(clone) != "first" {
		t.Errorf("the tasks' clone itself moved to %q", head(clone))
	}

	os.WriteFile(filepath.Join(a, "draft.txt"), []byte("kept"), 0o644)
	if again := talk("a"); again != a {
		t.Errorf("going on, a ran in %s, not its own worktree %s", again, a)
	}
	if _, err := os.Stat(filepath.Join(a, "draft.txt")); err != nil {
		t.Errorf("going on lost what it had in its worktree: %v", err)
	}

	os.RemoveAll(a)
	if again := talk("a"); again != a || head(again) != "first" {
		t.Errorf("with its worktree gone, a ran in %s at %q, not again on its own branch", again, head(again))
	}
}

func TestAConversationThatWaitsForTheUserStopsAfterAWhile(t *testing.T) {
	h, hd, _ := newHost(t)
	if err := h.Start("q", Spec{Idle: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("q", agent.UserLine("ASK"))
	chattest.Eventually(t, "the permission asked", func() bool { return hd.count("q", "can_use_tool") == 1 })
	time.Sleep(300 * time.Millisecond)
	if _, ok := hd.end("q"); ok {
		t.Fatal("it stopped while it asked the user something")
	}
	p, _ := agent.AskedPermission([]byte(hd.lines["q"][len(hd.lines["q"])-1]))
	_ = h.Write("q", agent.PermissionLine(p, agent.Allow, ""))
	chattest.Eventually(t, "it stops once it waits with nothing asked", func() bool { why, ok := hd.end("q"); return ok && why == EndIdle })
	if h.Len() != 0 {
		t.Errorf("still running: %v", h.Running())
	}
}

func TestAConversationLeavesAnAccountThatIsNoLongerItsOwn(t *testing.T) {
	h, hd, _ := newHost(t)
	old, other := t.TempDir(), t.TempDir()
	var now atomic.Value
	now.Store(old)
	h.Account = func() (string, error) { return now.Load().(string), nil }
	for _, id := range []string{"waits", "asks"} {
		if err := h.Start(id, Spec{Idle: time.Hour}); err != nil {
			t.Fatal(err)
		}
	}
	_ = h.Write("asks", agent.UserLine("ASK"))
	chattest.Eventually(t, "the permission asked", func() bool { return hd.count("asks", "can_use_tool") == 1 })
	h.Moved("")
	now.Store(other)
	h.Moved("")
	if err := h.Start("new", Spec{Idle: time.Hour}); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "the one that waits for the user to stop", func() bool { why, ok := hd.end("waits"); return ok && why == EndIdle })
	if got := h.Running(); !slices.Equal(got, []string{"asks", "new"}) {
		t.Fatalf("running: %v, not the one in a turn and the one with the new account", got)
	}
	hd.mu.Lock()
	p, _ := agent.AskedPermission([]byte(hd.lines["asks"][len(hd.lines["asks"])-1]))
	hd.mu.Unlock()
	_ = h.Write("asks", agent.PermissionLine(p, agent.Allow, ""))
	chattest.Eventually(t, "the one in a turn to stop once it ends", func() bool { why, ok := hd.end("asks"); return ok && why == EndIdle })
	// Signing in again in its own folder is another account too.
	h.Moved(old)
	h.Moved(other)
	chattest.Eventually(t, "the one whose folder has another account", func() bool { why, ok := hd.end("new"); return ok && why == EndIdle })
}

func TestAConversationThatStopsTakesWhatTheUserSaysThen(t *testing.T) {
	h, hd, _ := newHost(t)
	old, other := t.TempDir(), t.TempDir()
	var now atomic.Value
	now.Store(old)
	h.Account = func() (string, error) { return now.Load().(string), nil }
	stopping := func(id string) {
		t.Helper()
		if err := h.Start(id, Spec{Idle: time.Hour}); err != nil {
			t.Fatal(err)
		}
		_ = h.Write(id, agent.UserLine("first"))
		chattest.Eventually(t, "its first answer", func() bool { return hd.count(id, `"type":"result"`) == 1 })
		// As the timer leaves it, with its Claude Code yet to end.
		h.mu.Lock()
		h.convs[id].why = EndIdle
		h.mu.Unlock()
	}
	stopping("x")
	now.Store(other)
	h.mu.Lock()
	was := h.convs["x"]
	h.mu.Unlock()
	if err := h.Write("x", agent.UserLine("second")); err != nil {
		t.Fatal(err)
	}
	was.c.Close()
	chattest.Eventually(t, "the answer to what was said while it stopped", func() bool { return hd.count("x", `"type":"result"`) == 2 })
	if why, ok := hd.end("x"); ok {
		t.Errorf("it ended, %q, though the user had said something", why)
	}
	h.mu.Lock()
	is := h.convs["x"]
	h.mu.Unlock()
	if n := hd.count("x", `"claude_config":"`+old+`"`) + hd.count("x", `"claude_config":"`+other+`"`); n != 2 {
		t.Errorf("it said %d times which account it runs with, not once in each", n)
	}
	if is == was || is.config != other || is.spec.Resume == "" || is.spec.Resume != was.session {
		t.Errorf("it runs with %q in the session %q, not with %q in %q", is.config, is.spec.Resume, other, was.session)
	}

	// One closed before it runs again stays closed.
	stopping("y")
	if err := h.Write("y", agent.UserLine("second")); err != nil {
		t.Fatal(err)
	}
	h.Close("y")
	if why, ok := hd.end("y"); !ok || why != EndClosed || slices.Contains(h.Running(), "y") {
		t.Errorf("closed while it stopped: ended %q, %v, and runs %v", why, ok, h.Running())
	}
}

// A subagent in the background goes on until it ends, though the account of its conversation changed.
func TestAConversationWithASubagentInTheBackgroundDoesNotLeaveItsAccountYet(t *testing.T) {
	h, hd, _ := newHost(t)
	old, other := t.TempDir(), t.TempDir()
	var now atomic.Value
	now.Store(old)
	h.Account = func() (string, error) { return now.Load().(string), nil }
	for id, text := range map[string]string{"apart": "APART", "waits": "hi"} {
		if err := h.Start(id, Spec{Idle: time.Hour}); err != nil {
			t.Fatal(err)
		}
		_ = h.Write(id, agent.UserLine(text))
		chattest.Eventually(t, "its answer", func() bool { return hd.count(id, `"type":"result"`) == 1 })
	}
	now.Store(other)
	h.Moved("")
	chattest.Eventually(t, "the one with nothing in the background to stop", func() bool { _, ok := hd.end("waits"); return ok })
	time.Sleep(200 * time.Millisecond)
	if why, ok := hd.end("apart"); ok {
		t.Errorf("the one with a subagent in the background ended, %q", why)
	}
}

// What Write takes as the conversation ends is answered, and it refuses the rest: nothing falls in between.
func TestNothingTakenAsAConversationEndsIsLost(t *testing.T) {
	h, hd, _ := newHost(t)
	for i := range 10 {
		id := "c" + strconv.Itoa(i)
		if err := h.Start(id, Spec{Idle: time.Hour}); err != nil {
			t.Fatal(err)
		}
		// The answer to the commands it is asked for as it starts comes first: held by the lock below, it would keep its
		// Claude Code from ending.
		chattest.Eventually(t, "its commands", func() bool { return hd.count(id, "kamar-commands") > 0 })
		// As the timer leaves it. Its end waits for the lock first and what the user says next; letting go of the lock
		// and taking it back has Go hand it over in that order from then on, so that the message comes as soon as the
		// end lets go of it.
		h.mu.Lock()
		r := h.convs[id]
		r.why = EndIdle
		r.c.Close()
		<-r.c.Done()
		time.Sleep(5 * time.Millisecond)
		said := make(chan error, 1)
		go func() { said <- h.Write(id, agent.UserLine("hi")) }()
		time.Sleep(5 * time.Millisecond)
		h.mu.Unlock()
		h.mu.Lock()
		time.Sleep(2 * time.Millisecond)
		h.mu.Unlock()
		switch err := <-said; {
		case err == nil:
			chattest.Eventually(t, "the answer to what it took as it ended", func() bool { return hd.count(id, `"type":"result"`) > 0 })
		case !errors.Is(err, ErrNotRunning):
			t.Fatal(err)
		}
		h.Close(id)
	}
}

func TestAConversationThatFailsSaysWhy(t *testing.T) {
	h, hd, _ := newHost(t)
	if err := h.Start("x", Spec{}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("x", agent.UserLine("CRASH"))
	chattest.Eventually(t, "its end", func() bool { _, ok := hd.end("x"); return ok })
	if why, _ := hd.end("x"); why != EndFailed || hd.errs["x"] == nil || !strings.Contains(hd.errs["x"].Error(), "it broke") {
		t.Errorf("ended %q with %v", why, hd.errs["x"])
	}
}

func gitIn(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestAClosedConversationsWorktreeGoesUnlessItHoldsTheUsersWork(t *testing.T) {
	h, hd, _ := newHost(t)
	upstream := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "first"}} {
		if out, err := gitIn(upstream, args...); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	source := "file://" + upstream
	clone := repo.CloneDir(h.Data, source)
	branches := func() string {
		out, _ := gitIn(clone, "branch", "--list", "kamar/chat-*", "--format=%(refname:short)")
		return strings.TrimSpace(out)
	}
	start := func(id string) string {
		t.Helper()
		if err := h.Start(id, Spec{Repo: source}); err != nil {
			t.Fatal(err)
		}
		_ = h.Write(id, agent.UserLine("hi"))
		chattest.Eventually(t, id+"'s answer", func() bool { return hd.count(id, `"type":"result"`) >= 1 })
		return filepath.Join(h.Data, "chats", id)
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }

	clean := start("clean")
	dirty := start("dirty")
	os.WriteFile(filepath.Join(dirty, "draft.txt"), []byte("mine"), 0o644)
	committed := start("committed")
	if out, err := gitIn(committed, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "mine"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, id := range []string{"clean", "dirty", "committed"} {
		if err := h.End(id, source); err != nil {
			t.Errorf("ending %s: %v", id, err)
		}
	}
	if exists(clean) || strings.Contains(branches(), "kamar/chat-clean") {
		t.Errorf("a clean conversation left its worktree (%v) or its branch: %s", exists(clean), branches())
	}
	if !exists(filepath.Join(dirty, "draft.txt")) || !strings.Contains(branches(), "kamar/chat-dirty") {
		t.Errorf("a conversation with changes left uncommitted lost them, or its branch: %s", branches())
	}
	if exists(committed) || !strings.Contains(branches(), "kamar/chat-committed") {
		t.Errorf("a conversation with a commit origin lacks: worktree %v, branches %s", exists(committed), branches())
	}
	if out, _ := gitIn(clone, "worktree", "list"); strings.Count(out, "\n") != 2 {
		t.Errorf("the clone's worktrees:\n%s", out)
	}
	if err := Remove(h.Data, "home", ""); err != nil {
		t.Error(err)
	}
}
