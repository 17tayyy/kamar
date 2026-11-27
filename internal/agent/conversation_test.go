package agent_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
)

type lines struct {
	mu  sync.Mutex
	all []string
}

func (l *lines) add(line []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = append(l.all, string(line))
}

func (l *lines) count(sub string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, s := range l.all {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

func TestAChatRunsClaudeCodeAsTheUserDoesAndStaysAliveBetweenMessages(t *testing.T) {
	bin, dir := chattest.Claude(t)
	work := t.TempDir()
	t.Setenv("CLAUDECODE", "1")
	var out lines
	c, err := agent.StartChat(bin, agent.Chat{Dir: work, Model: "claude-opus-5-5", Permission: "manual", Resume: "s-old"}, out.add)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(agent.UserLine("hi")); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "the first turn", func() bool { return out.count(`"type":"result"`) == 1 })
	if err := c.Write(agent.UserLine("again")); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "the second turn", func() bool { return out.count(`"type":"result"`) == 2 })
	c.Close()
	<-c.Done()
	if c.Err() != nil {
		t.Errorf("a closed chat ended with %v", c.Err())
	}
	runs := chattest.Runs(t, dir)
	if len(runs) != 1 {
		t.Fatalf("claude ran %d times, not once for both messages", len(runs))
	}
	args := runs[0]
	for _, pair := range [][2]string{{"--input-format", "stream-json"}, {"--output-format", "stream-json"}, {"--permission-mode", "manual"},
		{"--permission-prompts", "host"}, {"--permission-prompt-tool", "stdio"}, {"--setting-sources", "user,project,local"},
		{"--model", "claude-opus-5-5"}, {"--resume", "s-old"}} {
		if i := slices.Index(args, pair[0]); i < 0 || i+1 >= len(args) || args[i+1] != pair[1] {
			t.Errorf("args lack %s %s: %v", pair[0], pair[1], args)
		}
	}
	for _, flag := range []string{"--include-partial-messages", "--verbose"} {
		if !slices.Contains(args, flag) {
			t.Errorf("args lack %s: %v", flag, args)
		}
	}
	for _, flag := range []string{"--strict-mcp-config", "--tools", "--disallowedTools", "--bare"} {
		if slices.Contains(args, flag) {
			t.Errorf("a chat runs with the user's whole Claude Code, yet its args have %s: %v", flag, args)
		}
	}
	if got := strings.TrimSpace(chattest.Read(t, dir, "pwd")); got != work {
		t.Errorf("ran in %s, not %s", got, work)
	}
	if err := c.Write(agent.UserLine("late")); err == nil {
		t.Error("writing to an ended chat worked")
	}
}

func TestTheDefaultPermissionModeIsAuto(t *testing.T) {
	args := agent.Chat{}.Args()
	if i := slices.Index(args, "--permission-mode"); i < 0 || args[i+1] != "auto" {
		t.Errorf("args = %v", args)
	}
	if slices.Contains(args, "--resume") || slices.Contains(args, "--model") {
		t.Errorf("args = %v", args)
	}
}

func TestAChatThatCrashesSaysWhy(t *testing.T) {
	bin, _ := chattest.Claude(t)
	c, err := agent.StartChat(bin, agent.Chat{Dir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Write(agent.UserLine("CRASH"))
	<-c.Done()
	if c.Err() == nil || !strings.Contains(c.Err().Error(), "it broke") {
		t.Errorf("err = %v", c.Err())
	}
}

func TestPermissionsAreAnsweredThroughTheInput(t *testing.T) {
	for _, tc := range []struct {
		decision string
		made     bool
	}{{agent.Allow, true}, {agent.Deny, false}} {
		t.Run(tc.decision, func(t *testing.T) {
			bin, dir := chattest.Claude(t)
			work := t.TempDir()
			var out lines
			var asked agent.PermissionAsked
			var once sync.Once
			ready := make(chan struct{})
			c, err := agent.StartChat(bin, agent.Chat{Dir: work}, func(line []byte) {
				out.add(line)
				if p, ok := agent.AskedPermission(line); ok {
					asked = p
					once.Do(func() { close(ready) })
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_ = c.Write(agent.UserLine("ASK"))
			<-ready
			if asked.ID != "p-1" || asked.Tool != "Bash" || !strings.Contains(string(asked.Input), "touch made.txt") || len(asked.Suggestions) != 1 {
				t.Fatalf("asked = %+v", asked)
			}
			_ = c.Write(agent.PermissionLine(asked, tc.decision, "not now"))
			chattest.Eventually(t, "the turn's end", func() bool { return out.count(`"type":"result"`) == 1 })
			if _, err := os.Stat(filepath.Join(work, "made.txt")); (err == nil) != tc.made {
				t.Errorf("made.txt made = %v, want %v", err == nil, tc.made)
			}
			if tc.decision == agent.Deny && !strings.Contains(chattest.Read(t, dir, "stdin"), "not now") {
				t.Errorf("the denial did not say why:\n%s", chattest.Read(t, dir, "stdin"))
			}
		})
	}
}

func TestAllowingForTheConversationKeepsTheRulesToIt(t *testing.T) {
	p := agent.PermissionAsked{ID: "p-9", Tool: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Suggestions: []json.RawMessage{
		json.RawMessage(`{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"ls"}],"behavior":"allow","destination":"localSettings"}`),
		json.RawMessage(`{"type":"setMode","mode":"acceptEdits","destination":"session"}`)}}
	var got struct {
		Response struct {
			RequestID string `json:"request_id"`
			Response  struct {
				Behavior    string           `json:"behavior"`
				Input       map[string]any   `json:"updatedInput"`
				Permissions []map[string]any `json:"updatedPermissions"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(agent.PermissionLine(p, agent.AllowAlways, ""), &got); err != nil {
		t.Fatal(err)
	}
	r := got.Response.Response
	if got.Response.RequestID != "p-9" || r.Behavior != "allow" || r.Input["command"] != "ls" || len(r.Permissions) != 1 ||
		r.Permissions[0]["destination"] != "session" || r.Permissions[0]["type"] != "addRules" {
		t.Errorf("answer = %+v", got)
	}
	if err := json.Unmarshal(agent.PermissionLine(agent.PermissionAsked{ID: "p-10", Tool: "Edit"}, agent.AllowAlways, ""), &got); err != nil {
		t.Fatal(err)
	}
	if ps := got.Response.Response.Permissions; len(ps) != 1 || !strings.Contains(mustJSON(ps[0]), `"toolName":"Edit"`) {
		t.Errorf("with no suggestion, the rule = %v", ps)
	}
}

func TestAnInterruptStopsTheTurn(t *testing.T) {
	bin, dir := chattest.Claude(t)
	var out lines
	c, err := agent.StartChat(bin, agent.Chat{Dir: t.TempDir()}, out.add)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.Write(agent.UserLine("SLOW"))
	chattest.Eventually(t, "the first fragment", func() bool { return out.count("Working") == 1 })
	_ = c.Write(agent.InterruptLine("i-1"))
	chattest.Eventually(t, "the turn's end", func() bool { return out.count(`"subtype":"error_during_execution"`) == 1 })
	if out.count(`"request_id":"i-1"`) != 1 || !strings.Contains(chattest.Read(t, dir, "stdin"), `"subtype":"interrupt"`) {
		t.Errorf("the interrupt did not go through:\n%s", strings.Join(out.all, "\n"))
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAnsweringAQuestionLetsItThroughWithTheAnswers(t *testing.T) {
	p := agent.PermissionAsked{ID: "q-1", Tool: "AskUserQuestion", Input: json.RawMessage(`{"questions":[{"question":"Which?","options":[{"label":"A"}]}]}`)}
	var got struct {
		Response struct {
			RequestID string `json:"request_id"`
			Response  struct {
				Behavior string `json:"behavior"`
				Input    struct {
					Questions []map[string]any  `json:"questions"`
					Answers   map[string]string `json:"answers"`
				} `json:"updatedInput"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(agent.AnswerLine(p, map[string]string{"Which?": "A"}), &got); err != nil {
		t.Fatal(err)
	}
	r := got.Response.Response
	if got.Response.RequestID != "q-1" || r.Behavior != "allow" || len(r.Input.Questions) != 1 || r.Input.Answers["Which?"] != "A" {
		t.Errorf("answer = %+v", got)
	}
}
