package chat

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/proc"
)

// TestFakeACPAgent is an agent of the Agent Client Protocol for the tests of Host, run as a process of its own.
func TestFakeACPAgent(t *testing.T) {
	if os.Getenv("KAMAR_FAKE_ACP") != "1" {
		t.Skip("run by the tests of Host with an agent of the protocol")
	}
	in := bufio.NewScanner(os.Stdin)
	fmt.Fprintln(os.Stderr, "npm notice: a new version of npm is out")
	send := func(m map[string]any) {
		m["jsonrpc"] = "2.0"
		b, _ := json.Marshal(m)
		fmt.Println(string(b))
	}
	update := func(u map[string]any) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1", "update": u}})
	}
	say := func(text string) {
		update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}})
	}
	if file := os.Getenv("KAMAR_FAKE_ACP_ENV"); file != "" {
		_ = os.WriteFile(file, []byte(strings.Join(os.Environ(), "\n")), 0o600)
	}
	if pidFile := os.Getenv("KAMAR_FAKE_ACP_CHILD"); pidFile != "" {
		// A child that outlives the agent unless its group is stopped, as an agent's own tools may: one that holds the
		// agent's output, which keeps it from ending, or one that does not.
		child := exec.Command("sleep", "600")
		if os.Getenv("KAMAR_FAKE_ACP_CHILD_OUTPUT") == "1" {
			child.Stderr = os.Stderr
		}
		_ = child.Start()
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
	}
	var prompt any
	for in.Scan() {
		var m struct {
			ID     any             `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		_ = json.Unmarshal(in.Bytes(), &m)
		switch m.Method {
		case "initialize":
			send(map[string]any{"id": m.ID, "result": map[string]any{"protocolVersion": 1,
				"agentCapabilities": map[string]any{"loadSession": os.Getenv("KAMAR_FAKE_ACP_LOAD") == "1",
					"promptCapabilities": map[string]any{"image": os.Getenv("KAMAR_FAKE_ACP_IMAGES") == "1"}},
				"authMethods": []any{map[string]any{"id": "chat-gpt", "name": "Login with ChatGPT"}, map[string]any{"id": "api-key", "name": "Use OPENAI_API_KEY"}}}})
		case "session/new":
			if os.Getenv("KAMAR_FAKE_ACP_AUTH") == "1" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
				continue
			}
			servers, _ := json.Marshal(m.Params["mcpServers"])
			send(map[string]any{"id": m.ID, "result": map[string]any{"sessionId": "s1",
				"models": map[string]any{"currentModelId": "m1", "availableModels": []any{map[string]any{"modelId": "m1", "name": "M1"}}}}})
			say("servers " + string(servers))
		case "session/set_model":
			if m.Params["modelId"] != "m1" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32602, "message": "unknown model"}})
				continue
			}
			send(map[string]any{"id": m.ID, "result": map[string]any{}})
		case "session/load":
			say("what was said before")
			send(map[string]any{"id": m.ID, "result": nil})
		case "session/prompt":
			text, _ := json.Marshal(m.Params["prompt"])
			if strings.Contains(string(text), "LIMIT") {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32603, "message": "usage limit reached"}})
				continue
			}
			if strings.Contains(string(text), "ASK") {
				prompt = m.ID
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c2", "title": "touch made.txt", "kind": "execute", "status": "pending"})
				send(map[string]any{"id": "p1", "method": "session/request_permission", "params": map[string]any{"sessionId": "s1",
					"toolCall": map[string]any{"toolCallId": "c2", "title": "touch made.txt", "kind": "execute", "rawInput": map[string]any{"command": "touch made.txt"}},
					"options": []any{
						map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
						map[string]any{"optionId": "always", "name": "Always", "kind": "allow_always"},
						map[string]any{"optionId": "no", "name": "Reject", "kind": "reject_once"},
					}}})
				continue
			}
			update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "kamar.list_tasks", "kind": "other", "status": "in_progress",
				"rawInput": map[string]any{"server": "kamar", "tool": "list_tasks"}})
			update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "no tasks"}}}})
			say("you said " + string(text))
			send(map[string]any{"id": m.ID, "result": map[string]any{"stopReason": "end_turn"}})
		case "":
			if m.ID == "p1" {
				var r struct {
					Outcome struct {
						Outcome  string `json:"outcome"`
						OptionID string `json:"optionId"`
					} `json:"outcome"`
				}
				_ = json.Unmarshal(m.Result, &r)
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c2", "status": "completed"})
				say("picked " + r.Outcome.Outcome + " " + r.Outcome.OptionID)
				send(map[string]any{"id": prompt, "result": map[string]any{"stopReason": "end_turn"}})
			}
		}
	}
	os.Exit(0)
}

// fakeACP runs conversations of Host with TestFakeACPAgent, and keeps what they said.
type fakeACP struct {
	t     *testing.T
	h     *Host
	mu    sync.Mutex
	rd    Reader
	evs   []Event
	lines [][]byte
	reads []Read
	ended chan string
	seen  chan Event
}

func newFakeACP(t *testing.T, env ...string) *fakeACP {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	ACPAgents["fake"] = []string{os.Args[0], "-test.run=^TestFakeACPAgent$"}
	t.Cleanup(func() { delete(ACPAgents, "fake") })
	f := &fakeACP{t: t, ended: make(chan string, 1), seen: make(chan Event, 64)}
	f.h = &Host{Data: t.TempDir(), Env: append([]string{"KAMAR_FAKE_ACP=1"}, env...), OnLine: func(_ string, line []byte) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.lines = append(f.lines, line)
		r := f.rd.Line(line)
		f.reads = append(f.reads, r)
		for _, e := range r.Events {
			if e.Kind == Delta {
				continue
			}
			f.evs = append(f.evs, e)
			f.seen <- e
		}
	}, OnEnd: func(_, why string, _ error) { f.ended <- why }}
	return f
}

// wait waits for an event of the kind given.
func (f *fakeACP) wait(kind string) Event {
	f.t.Helper()
	for {
		select {
		case e := <-f.seen:
			if e.Kind == kind {
				return e
			}
		case <-time.After(20 * time.Second):
			f.t.Fatalf("no %s came", kind)
		}
	}
}

func (f *fakeACP) said() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var got []string
	for _, e := range f.evs {
		got = append(got, e.Kind+":"+e.ToolID+":"+e.Tool+":"+e.Code+":"+e.Text+":"+e.Stop)
	}
	return strings.Join(got, "\n")
}

func TestHostTalksWithAnACPAgentAndStopsOnceItIsQuiet(t *testing.T) {
	t.Setenv("KAMAR_DATA", "")
	t.Setenv("XDG_CONFIG_HOME", "/srv/conf")
	t.Setenv("XDG_DATA_HOME", "")
	f := newFakeACP(t)
	if err := f.h.Start("c1", Spec{Provider: "fake", Idle: 300 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	defer f.h.Close("c1")
	if err := f.h.Say("c1", Message{Text: "list my tasks"}); err != nil {
		t.Fatal(err)
	}
	f.wait(TurnEnd)
	if f.h.InTurn("c1") {
		t.Error("the conversation is still in its turn once it ended")
	}
	select {
	case why := <-f.ended:
		if why != EndIdle {
			t.Errorf("it ended %s", why)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a quiet conversation did not stop")
	}
	kamar, _ := json.Marshal([]any{map[string]any{"name": "kamar", "command": kamarBinary(), "args": []string{"mcp"},
		"env": []any{map[string]string{"name": "CLAUDE_CODE_SESSION_ID", "value": "c1"}, map[string]string{"name": "KAMAR_DATA", "value": f.h.Data},
			map[string]string{"name": "XDG_CONFIG_HOME", "value": "/srv/conf"}}}})
	want := strings.Join([]string{
		"text::::servers " + string(kamar) + ":",
		"tool_use:c1:mcp__kamar__list_tasks:::",
		"tool_result:c1:::no tasks:",
		`text::::you said [{"text":"list my tasks","type":"text"}]:`,
		"turn_end:::::end_turn",
	}, "\n")
	if got := f.said(); got != want {
		t.Fatalf("events =\n%s\nwant\n%s", got, want)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	starts, offered := 0, ""
	for _, r := range f.reads {
		if len(r.Models) > 0 {
			b, _ := json.Marshal(r.Models)
			offered = string(b)
		}
		if r.Starts {
			starts++
			if r.SessionID != "s1" || r.Model != "m1" {
				t.Errorf("the turn started with session %q, model %q", r.SessionID, r.Model)
			}
		}
	}
	if starts != 1 {
		t.Errorf("%d turns started", starts)
	}
	if offered != `[{"id":"m1","name":"M1"}]` {
		t.Errorf("the models it offers = %s", offered)
	}
}

func TestTheUserAnswersWhatAnACPAgentAsks(t *testing.T) {
	for decision, want := range map[string]string{agent.Allow: "picked selected yes", agent.AllowAlways: "picked selected always", agent.Deny: "picked selected no"} {
		t.Run(decision, func(t *testing.T) {
			f := newFakeACP(t)
			if err := f.h.Start("c1", Spec{Provider: "fake", Idle: time.Minute}); err != nil {
				t.Fatal(err)
			}
			defer f.h.Close("c1")
			if err := f.h.Say("c1", Message{Text: "ASK to touch it"}); err != nil {
				t.Fatal(err)
			}
			e := f.wait(Permission)
			if e.Permission == nil || e.Permission.Tool != "touch made.txt" || string(e.Permission.Input) != `{"command":"touch made.txt"}` || e.Permission.ToolUseID != "c2" {
				t.Fatalf("permission = %+v", e.Permission)
			}
			f.h.mu.Lock()
			asking := f.h.convs["c1"].asking
			f.h.mu.Unlock()
			if !asking {
				t.Error("the conversation does not say it waits for the user")
			}
			if err := f.h.Write("c1", agent.PermissionLine(*e.Permission, decision, "")); err != nil {
				t.Fatal(err)
			}
			f.wait(TurnEnd)
			if got := f.said(); !strings.Contains(got, "text::::"+want+":") {
				t.Fatalf("events =\n%s", got)
			}
		})
	}
}

func TestAnACPAgentGoesOnWithItsSessionOrSaysItCannot(t *testing.T) {
	f := newFakeACP(t, "KAMAR_FAKE_ACP_LOAD=1")
	if err := f.h.Start("c1", Spec{Provider: "fake", Resume: "s0"}); err != nil {
		t.Fatal(err)
	}
	if err := f.h.Say("c1", Message{Text: "and now?"}); err != nil {
		t.Fatal(err)
	}
	f.wait(TurnEnd)
	f.h.Close("c1")
	got := f.said()
	if strings.Contains(got, "what was said before") || strings.Contains(got, "servers ") || strings.Contains(got, NoticeNotResumed) {
		t.Fatalf("going on with its session, it said\n%s", got)
	}
	f.mu.Lock()
	for _, r := range f.reads {
		if r.Starts && r.SessionID != "s0" {
			t.Errorf("it went on in session %q", r.SessionID)
		}
	}
	f.mu.Unlock()

	g := newFakeACP(t)
	if err := g.h.Start("c2", Spec{Provider: "fake", Resume: "s0"}); err != nil {
		t.Fatal(err)
	}
	defer g.h.Close("c2")
	n := g.wait(Notice)
	if n.Code != NoticeNotResumed || n.Text == "" {
		t.Fatalf("notice = %+v", n)
	}
}

func TestAnACPAgentThatFailsSaysWhy(t *testing.T) {
	ACPAgents["broken"] = []string{"sh", "-c", "echo no account here >&2; exit 3"}
	t.Cleanup(func() { delete(ACPAgents, "broken") })
	t.Setenv("HOME", t.TempDir())
	h := &Host{Data: t.TempDir()}
	err := h.Start("c1", Spec{Provider: "broken"})
	if err == nil || !strings.Contains(err.Error(), "no account here") {
		t.Fatalf("err = %v", err)
	}
}

func TestClosingAnACPAgentStopsWhatItStarted(t *testing.T) {
	for name, output := range map[string]string{"holding its output": "1", "apart": "0"} {
		t.Run(name, func(t *testing.T) { closingStops(t, output) })
	}
}

func closingStops(t *testing.T, output string) {
	grace := acpGrace
	acpGrace = 200 * time.Millisecond
	t.Cleanup(func() { acpGrace = grace })
	pidFile := filepath.Join(t.TempDir(), "child")
	f := newFakeACP(t, "KAMAR_FAKE_ACP_CHILD="+pidFile, "KAMAR_FAKE_ACP_CHILD_OUTPUT="+output)
	if err := f.h.Start("c1", Spec{Provider: "fake"}); err != nil {
		t.Fatal(err)
	}
	var pid int
	for range 100 {
		if b, err := os.ReadFile(pidFile); err == nil && len(b) > 0 {
			pid, _ = strconv.Atoi(string(b))
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 || syscall.Kill(pid, 0) != nil {
		t.Fatalf("the agent's child is not running (%d)", pid)
	}
	f.h.Close("c1")
	for range 100 {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatal("the agent's child outlived the conversation")
}

func TestAnACPAgentWithNoLoginSaysHowToLogIn(t *testing.T) {
	f := newFakeACP(t, "KAMAR_FAKE_ACP_AUTH=1")
	err := f.h.Start("c1", Spec{Provider: "fake"})
	if err == nil || !strings.Contains(err.Error(), "fake needs a login on this computer, as its own command does (Login with ChatGPT; Use OPENAI_API_KEY)") ||
		!strings.Contains(err.Error(), "Authentication required") || strings.Contains(err.Error(), "npm notice") {
		t.Fatalf("err = %v", err)
	}
}

func TestAnACPAgentThatRefusesTheModelSaysSo(t *testing.T) {
	f := newFakeACP(t)
	if err := f.h.Start("c1", Spec{Provider: "fake", Model: "gone"}); err != nil {
		t.Fatal(err)
	}
	defer f.h.Close("c1")
	n := f.wait(Notice)
	if n.Code != NoticeModelRefused || !strings.Contains(n.Text, "gone") || !strings.Contains(n.Text, "unknown model") {
		t.Fatalf("notice = %+v", n)
	}
	if err := f.h.Say("c1", Message{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	f.wait(TurnEnd)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reads {
		if r.Starts && r.Model != "m1" {
			t.Errorf("the turn says model %q, not the one it goes on with", r.Model)
		}
	}
}

// The account of the conversations is Claude Code's: an agent of the protocol neither says it nor stops when it changes.
func TestAnACPAgentRunsWithoutTheAccountOfTheConversations(t *testing.T) {
	f := newFakeACP(t)
	f.h.Account = func() (string, error) { return "/elsewhere", nil }
	if err := f.h.Start("c1", Spec{Provider: "fake"}); err != nil {
		t.Fatal(err)
	}
	defer f.h.Close("c1")
	f.h.Moved("/elsewhere")
	if err := f.h.Say("c1", Message{Text: "list my tasks"}); err != nil {
		t.Fatal(err)
	}
	f.wait(TurnEnd)
	select {
	case why := <-f.ended:
		t.Fatalf("it ended %s once the account of the conversations changed", why)
	case <-time.After(leaveAfter + time.Second):
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, line := range f.lines {
		if strings.Contains(string(line), accountLine) {
			t.Errorf("it said an account: %s", line)
		}
	}
}

// The key kamar's tasks run with is Claude Code's alone: an agent of the protocol is started without it.
func TestAnACPAgentNeverGetsTheKeyOfTheTasks(t *testing.T) {
	file := filepath.Join(t.TempDir(), "env")
	f := newFakeACP(t, "KAMAR_FAKE_ACP_ENV="+file)
	folder := filepath.Join(os.Getenv("HOME"), ".claude-api")
	t.Setenv("CLAUDE_CONFIG_DIR", folder)
	t.Cleanup(func() { account.UsePaid(nil) })
	for _, p := range []account.Paid{
		{Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-ant-acp"}},
		{Kind: account.Bedrock, Region: "us-east-1", Secrets: map[string]string{account.BedrockKey: "sk-ant-acp"}},
	} {
		p.Folder = "~/.claude-api"
		if err := account.UsePaid([]account.Paid{p}); err != nil {
			t.Fatal(err)
		}
		if env := strings.Join(proc.ClaudeEnv(), "\n"); !strings.Contains(env, "sk-ant-acp") {
			t.Fatalf("Claude Code does not run with the %s", p.Kind)
		}
		if err := f.h.Start("c1", Spec{Provider: "fake"}); err != nil {
			t.Fatal(err)
		}
		if err := f.h.Say("c1", Message{Text: "list my tasks"}); err != nil {
			t.Fatal(err)
		}
		f.wait(TurnEnd)
		f.h.Close("c1")
		<-f.ended
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if env := string(raw); strings.Contains(env, "sk-ant-acp") || strings.Contains(env, "ANTHROPIC_") || strings.Contains(env, "AWS_") || strings.Contains(env, "CLAUDE_CODE_USE_") {
			t.Errorf("with the %s, the agent was given the account's variables", p.Kind)
		}
		os.Remove(file)
	}
}

// A turn the agent fails says why, as one of Claude Code's does.
func TestAnACPTurnThatFailsSaysWhy(t *testing.T) {
	f := newFakeACP(t)
	if err := f.h.Start("c1", Spec{Provider: "fake"}); err != nil {
		t.Fatal(err)
	}
	defer f.h.Close("c1")
	if err := f.h.Say("c1", Message{Text: "LIMIT"}); err != nil {
		t.Fatal(err)
	}
	e := f.wait(TurnEnd)
	if e.Stop != StopFailed || !e.IsError || e.Text != "acp: usage limit reached (-32603)" {
		t.Fatalf("the turn ended %+v", e)
	}
}

// An image the user attaches goes to an agent that takes images as one; one that does not reads only that the file is on
// the disk, not that it is shown.
func TestAnACPAgentSeesTheImagesItTakes(t *testing.T) {
	for _, images := range []bool{true, false} {
		t.Run(map[bool]string{true: "takes_them", false: "takes_none"}[images], func(t *testing.T) {
			var env []string
			if images {
				env = append(env, "KAMAR_FAKE_ACP_IMAGES=1")
			}
			f := newFakeACP(t, env...)
			if err := f.h.Start("c1", Spec{Provider: "fake"}); err != nil {
				t.Fatal(err)
			}
			defer f.h.Close("c1")
			if err := f.h.Say("c1", Message{Text: "look", Files: []Attachment{{Name: "dot.png", Type: "image/png", Data: []byte("png")}}}); err != nil {
				t.Fatal(err)
			}
			f.wait(TurnEnd)
			said := f.said()
			if got := strings.Contains(said, `{"data":"cG5n","mimeType":"image/png","type":"image"}`); got != images {
				t.Errorf("the image went as one: %v\n%s", got, said)
			}
			if got := strings.Contains(said, shownAsImage); got != images {
				t.Errorf("the text says it is shown: %v\n%s", got, said)
			}
			if !strings.Contains(said, "dot.png (image/png, ") {
				t.Errorf("the text does not list the file\n%s", said)
			}
		})
	}
}
