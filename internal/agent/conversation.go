package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
)

// Chat is a conversation with Claude Code as the user runs it: with the user's own settings, plugins and MCP servers,
// in Dir, which stays alive between messages. Each permission it would ask for reaches kamar as a control request,
// for the user to answer. Resume goes on in a session it had before.
type Chat struct {
	Dir        string
	Model      string
	Effort     string
	Permission string
	Resume     string
	Env        []string
	// AddDirs are folders besides Dir that Claude Code may read and work in, such as the one of the files attached.
	AddDirs []string
	// ConfigDir is the folder of the Claude Code configuration and login it runs with; empty for those kamar runs with.
	ConfigDir string
}

// Args are the arguments of claude for the conversation.
func (c Chat) Args() []string {
	mode := c.Permission
	if mode == "" {
		mode = "auto"
	}
	a := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--include-partial-messages", "--verbose",
		"--permission-mode", mode, "--permission-prompts", "host", "--permission-prompt-tool", "stdio",
		"--setting-sources", "user,project,local"}
	if c.Model != "" {
		a = append(a, "--model", c.Model)
	}
	if c.Effort != "" {
		a = append(a, "--effort", c.Effort)
	}
	if c.Resume != "" {
		a = append(a, "--resume", c.Resume)
	}
	for _, d := range c.AddDirs {
		a = append(a, "--add-dir", d)
	}
	return a
}

// Conversation is a running Chat: what is written to it goes to Claude Code's input, and each line of its output goes
// to the function StartChat was given, in order, until it ends.
type Conversation struct {
	cmd    *exec.Cmd
	mu     sync.Mutex
	stdin  io.WriteCloser
	closed bool
	done   chan struct{}
	err    error
	stderr tail
	grace  time.Duration
}

// StartChat starts c with claude at bin, handing each line it writes to out.
// InChat is set in the environment of the agent of a conversation of kamar's app, and so in its MCP servers'.
const InChat = "KAMAR_CHAT"

func StartChat(bin string, c Chat, out func(line []byte)) (*Conversation, error) {
	if bin == "" {
		bin = "claude"
	}
	cmd := proc.Command(bin, c.Args()...)
	cmd.Dir = c.Dir
	cmd.Env = append(chatEnv(c.ConfigDir), proc.RunEnvFor(c.ConfigDir, c.Env)...)
	folder := proc.ClaudeFolder(cmd.Env)
	// What a subagent writes comes too, besides what it does: as a variable and not its flag, which a Claude Code from
	// before it would refuse to start with.
	cmd.Env = append(cmd.Env, "CLAUDE_CODE_FORWARD_SUBAGENT_TEXT=1")
	// kamar mcp, under it, knows the conversation hears of its tasks from kamar itself.
	cmd.Env = append(cmd.Env, InChat+"=1")
	// Without it, Claude Code under -p has no list of tasks (TaskCreate, TaskUpdate), which the app shows as the turn's steps.
	cmd.Env = append(cmd.Env, "CLAUDE_CODE_ENABLE_TODO_TOOLS=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	v := &Conversation{cmd: cmd, stdin: stdin, done: make(chan struct{}), grace: 10 * time.Second}
	cmd.Stderr = &v.stderr
	proc.OwnGroup(cmd)
	ended := proc.ClaudeRuns(folder)
	if err := proc.Start(cmd); err != nil {
		ended()
		return nil, err
	}
	go func() {
		br := bufio.NewReaderSize(stdout, 1<<16)
		for {
			line, err := br.ReadBytes('\n')
			if line = bytes.TrimSpace(line); len(line) > 0 {
				chatSpent(folder, line)
				if out != nil {
					out(line)
				}
			}
			if err != nil {
				break
			}
		}
		werr := cmd.Wait()
		ended()
		v.mu.Lock()
		closed := v.closed
		v.closed = true
		v.mu.Unlock()
		if werr != nil && !closed {
			if tail := v.stderr.String(); tail != "" {
				werr = errors.New(werr.Error() + ": " + tail)
			}
			v.err = werr
		}
		close(v.done)
	}()
	return v, nil
}

// chatSpent tells OnSpent what a turn of a conversation left its session at, when line is the turn's result.
func chatSpent(folder string, line []byte) {
	if OnSpent == nil || !bytes.Contains(line, []byte(`"total_cost_usd"`)) {
		return
	}
	var e struct {
		Type    string  `json:"type"`
		Session string  `json:"session_id"`
		USD     float64 `json:"total_cost_usd"`
	}
	if json.Unmarshal(line, &e) == nil && e.Type == "result" {
		spent(folder, e.Session, e.USD)
	}
}

// ChatEnv is what any agent of a conversation of the user's gets of kamar's environment, as chatEnv with the
// configuration kamar runs with.
func ChatEnv() []string { return chatEnv("") }

// chatEnv is what a conversation gets of kamar's environment: what ClaudeEnvIn keeps, and what the user's tools may need
// besides, such as the shell and the SSH agent; never the variables of a Claude Code session that started kamar.
func chatEnv(configDir string) []string {
	env := proc.ClaudeEnvIn(configDir)
	for _, k := range []string{"SHELL", "TERM", "TZ", "LC_ALL", "XDG_RUNTIME_DIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "SSH_AUTH_SOCK"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// Write sends line to Claude Code as it is, such as a message or the answer to a permission.
func (v *Conversation) Write(line []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return ErrChatEnded
	}
	_, err := v.stdin.Write(append(bytes.TrimSpace(line), '\n'))
	return err
}

// ErrChatEnded is how Write says the conversation's Claude Code is no longer running.
var ErrChatEnded = errors.New("the conversation's Claude Code has ended")

// Done closes once Claude Code has ended.
func (v *Conversation) Done() <-chan struct{} { return v.done }

// Err is why Claude Code ended, once Done is closed: nil when it was closed or ended well.
func (v *Conversation) Err() error { return v.err }

// Close ends the conversation: its input closes, which ends Claude Code once it is done, and what is still running
// after a while is stopped.
func (v *Conversation) Close() {
	v.mu.Lock()
	if !v.closed {
		v.closed = true
		v.stdin.Close()
	}
	v.mu.Unlock()
	select {
	case <-v.done:
		return
	case <-time.After(v.grace):
	}
	proc.Terminate(v.cmd)
	select {
	case <-v.done:
	case <-time.After(v.grace):
		proc.Kill(v.cmd)
		<-v.done
	}
}

// UserLine is a message of the user's, as Claude Code reads it.
func UserLine(text string) []byte {
	line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user",
		"content": []map[string]string{{"type": "text", "text": text}}}})
	return line
}

// InterruptLine asks Claude Code to stop the turn it is in, as id.
func InterruptLine(id string) []byte {
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id, "request": map[string]string{"subtype": "interrupt"}})
	return line
}

// CommandsLine asks Claude Code, as id, for the commands and skills the user can call with a slash. It takes it once, and
// before any message.
func CommandsLine(id string) []byte {
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id, "request": map[string]string{"subtype": "initialize"}})
	return line
}

// What ModelLines and SettingsLine ask, after their id: Claude Code answers each with the id it came with.
const (
	ModelRequest    = "-model"
	ModeRequest     = "-mode"
	EffortRequest   = "-effort"
	SettingsRequest = "-settings"
)

// ModelLines have Claude Code go on with a model and an effort, from its next answer on, as id. An empty one is its own,
// and nil stays.
func ModelLines(id string, model, effort *string) [][]byte {
	var out [][]byte
	add := func(id string, request map[string]any) {
		line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id, "request": request})
		out = append(out, line)
	}
	if model != nil {
		name := *model
		if name == "" {
			name = "default"
		}
		add(id+ModelRequest, map[string]any{"subtype": "set_model", "model": name})
	}
	if effort != nil {
		var level any
		if *effort != "" {
			level = *effort
		}
		add(id+EffortRequest, map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": level}})
	}
	return out
}

// ModeLine asks Claude Code, as id with ModeRequest after it, to go on in the permission mode mode.
func ModeLine(id, mode string) []byte {
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id + ModeRequest,
		"request": map[string]any{"subtype": "set_permission_mode", "mode": mode}})
	return line
}

// FastLine asks Claude Code, as id, to turn its fast mode on or off.
func FastLine(id string, on bool) []byte {
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id,
		"request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"fastMode": on}}})
	return line
}

// SettingsLine asks Claude Code, as id, which model and effort it goes on with: it answers well also to an effort it does
// not take. It does several requests at once, so this one goes once it answered those of ModelLines.
func SettingsLine(id string) []byte {
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id + SettingsRequest, "request": map[string]string{"subtype": "get_settings"}})
	return line
}

// PermissionAsked is a permission Claude Code asks for: a use of a tool, with what it would change for good to let it
// through without asking again.
type PermissionAsked struct {
	ID          string            `json:"id"`
	Tool        string            `json:"tool"`
	Input       json.RawMessage   `json:"input,omitempty"`
	Description string            `json:"description,omitempty"`
	Suggestions []json.RawMessage `json:"suggestions,omitempty"`
	ToolUseID   string            `json:"tool_use_id,omitempty"`
	BlockedPath string            `json:"blocked_path,omitempty"`
}

// AskedPermission reads the permission a control request asks for, or says the line is no such request.
func AskedPermission(line []byte) (PermissionAsked, bool) {
	var e struct {
		Type    string `json:"type"`
		ID      string `json:"request_id"`
		Request struct {
			Subtype     string            `json:"subtype"`
			Tool        string            `json:"tool_name"`
			Input       json.RawMessage   `json:"input"`
			Description string            `json:"description"`
			Suggestions []json.RawMessage `json:"permission_suggestions"`
			ToolUseID   string            `json:"tool_use_id"`
			BlockedPath string            `json:"blocked_path"`
		} `json:"request"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "control_request" || e.Request.Subtype != "can_use_tool" || e.ID == "" {
		return PermissionAsked{}, false
	}
	r := e.Request
	return PermissionAsked{ID: e.ID, Tool: r.Tool, Input: r.Input, Description: r.Description, Suggestions: r.Suggestions,
		ToolUseID: r.ToolUseID, BlockedPath: r.BlockedPath}, true
}

// The ways the user answers a permission.
const (
	Allow       = "allow"
	AllowAlways = "allow_always"
	Deny        = "deny"
)

// PermissionLine is the answer to p: Allow lets this use through, AllowAlways also lets the like of it through for
// the rest of the conversation, and Deny refuses it, with message telling Claude why when it says something.
func PermissionLine(p PermissionAsked, decision, message string) []byte {
	var answer map[string]any
	switch decision {
	case Allow, AllowAlways:
		input := p.Input
		if len(input) == 0 {
			input = json.RawMessage(`{}`)
		}
		answer = map[string]any{"behavior": "allow", "updatedInput": input}
		if decision == AllowAlways {
			answer["updatedPermissions"] = forSession(p)
		}
	default:
		if strings.TrimSpace(message) == "" {
			message = "The user denied this."
		}
		answer = map[string]any{"behavior": "deny", "message": message}
	}
	line, _ := json.Marshal(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success",
		"request_id": p.ID, "response": answer}})
	return line
}

// Answer is how the user answers the questions Claude Code asks with its AskUserQuestion tool.
const Answer = "answer"

// AnswerLine lets p, a call to AskUserQuestion, through with the user's answers, by question: Claude Code takes them
// as the tool's result.
func AnswerLine(p PermissionAsked, answers map[string]string) []byte {
	input := map[string]any{}
	_ = json.Unmarshal(p.Input, &input)
	if input == nil {
		input = map[string]any{}
	}
	input["answers"] = answers
	line, _ := json.Marshal(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success",
		"request_id": p.ID, "response": map[string]any{"behavior": "allow", "updatedInput": input}}})
	return line
}

// forSession are the rules Claude Code suggested to let the like of p through, kept to this conversation; a rule for
// the whole tool when it suggested none.
func forSession(p PermissionAsked) []any {
	var out []any
	for _, raw := range p.Suggestions {
		var s map[string]any
		if json.Unmarshal(raw, &s) != nil {
			continue
		}
		if t, _ := s["type"].(string); t != "addRules" && t != "addDirectories" {
			continue
		}
		s["destination"] = "session"
		out = append(out, s)
	}
	if len(out) == 0 && p.Tool != "" {
		out = append(out, map[string]any{"type": "addRules", "rules": []map[string]string{{"toolName": p.Tool}}, "behavior": "allow",
			"destination": "session"})
	}
	return out
}
