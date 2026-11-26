package chat

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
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
				return r.Events[2].Tool == "Bash" && string(r.Events[2].Input) == `{"command":"ls"}`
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
				return r.Events[0].CostUSD == 0.5 && r.Events[0].Tokens.Output == 2 && r.Events[1].Subtype == "success"
			}},
		{`{"type":"system","subtype":"session_title","title":"Fix the login"}`, nil, func(r Read) bool { return r.Title == "Fix the login" }},
		{`not json`, nil, nil},
	} {
		r := ReadLine([]byte(tc.line))
		if !slices.Equal(kinds(r.Events), tc.kinds) || (tc.check != nil && !tc.check(r)) {
			t.Errorf("%s:\n%+v", tc.line, r)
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

func TestAConversationInARepositoryClonesItTheFirstTime(t *testing.T) {
	h, hd, dir := newHost(t)
	upstream := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "first"}} {
		if out, err := gitIn(upstream, args...); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	source := "file://" + upstream
	if err := h.Start("c", Spec{Repo: source}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("c", agent.UserLine("hi"))
	chattest.Eventually(t, "its answer", func() bool { return hd.count("c", `"type":"result"`) == 1 })
	got := strings.TrimSpace(chattest.Read(t, dir, "pwd"))
	if _, err := os.Stat(filepath.Join(got, ".git")); err != nil || !strings.HasPrefix(got, h.Data) {
		t.Errorf("ran in %s, not in a clone in kamar's data folder", got)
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
