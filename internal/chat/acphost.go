package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/acp"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/proc"
)

// ACPAgents are the commands that run the providers kamar talks with over the Agent Client Protocol, by provider.
var ACPAgents = map[string][]string{
	"codex":    {"npx", "-y", "@agentclientprotocol/codex-acp@2.16.1"},
	"opencode": {"opencode", "acp"},
	"gemini":   {"gemini", "--experimental-acp"},
}

// kamarBinary is the kamar the agent runs as its MCP server: this one.
var kamarBinary = func() string {
	self, _ := os.Executable()
	return self
}

// kamarEnv is what kamar's MCP server needs to be this kamar's, as an agent starts it with little of its own environment:
// the data folder, and the folders its configuration, such as a worker's, is in when they are not the default ones. Its
// session is the conversation chat, which stays as the agent starts again, for the tasks it made and follows to stay its.
func kamarEnv(data, chat string) []acp.EnvVariable {
	var env []acp.EnvVariable
	if chat != "" {
		env = append(env, acp.EnvVariable{Name: "CLAUDE_CODE_SESSION_ID", Value: chat})
	}
	if data != "" {
		env = append(env, acp.EnvVariable{Name: "KAMAR_DATA", Value: data})
	}
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, acp.EnvVariable{Name: k, Value: v})
		}
	}
	if len(env) > 0 {
		return env
	}
	return nil
}

// acpGrace is how long an agent has to end once its input closes, and then once it is asked to stop, before it is killed.
var acpGrace = 10 * time.Second

// eventLine is a line of kamar's own that carries an event read from a provider other than Claude Code, and modelsLine
// one that says the models its session offers.
const (
	eventLine  = "kamar_event"
	modelsLine = "kamar_models"
)

// session is a conversation's agent as Host runs it: Claude Code, or an agent of the Agent Client Protocol.
type session interface {
	Write(line []byte) error
	Done() <-chan struct{}
	Err() error
	Close()
}

// acpSpec is how an agent of the protocol starts: the folder it works in, its model, the session it goes on with, the
// conversation's permission mode and the environment kamar adds.
type acpSpec struct {
	Provider, Dir, Model, Resume, Permission string
	// Data is kamar's data folder, which its MCP server reads, and Chat the conversation's id.
	Data, Chat string
	Env        []string
}

// acpChat runs a conversation with an agent of the Agent Client Protocol, taking the lines Host writes to Claude Code
// and saying what the agent does in lines Reader reads.
type acpChat struct {
	c          *acp.Client
	stop       func(kill bool)
	say        func([]byte)
	model      string
	permission string
	stderr     tailBuffer
	grace      time.Duration

	mu      sync.Mutex
	session string
	loading bool
	rd      ACPReader
	asks    map[string]chan string
	asked   int
	turns   chan []acp.ContentBlock
	// images says the agent takes images in a prompt.
	images bool
	first  []Event
	lines  [][]byte
	err    error
	closed bool
	done   chan struct{}
	ended  sync.Once
}

// startACP starts the provider's agent in dir, with kamar's MCP server, and the session of the conversation: the one it
// had when the agent can load it, or a new one, which the thread then says.
func startACP(spec acpSpec, say func([]byte)) (*acpChat, error) {
	argv, ok := ACPAgents[spec.Provider]
	if !ok {
		return nil, fmt.Errorf("kamar talks with no provider %q", spec.Provider)
	}
	cmd := proc.Command(argv[0], argv[1:]...)
	cmd.Dir = spec.Dir
	cmd.Env = append(agent.ChatEnv(), proc.WithoutClaudeAccount(spec.Env)...)
	a := &acpChat{say: say, model: spec.Model, permission: spec.Permission, turns: make(chan []acp.ContentBlock, 64), done: make(chan struct{}),
		asks: map[string]chan string{}, grace: acpGrace}
	cmd.Stderr = &a.stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	proc.OwnGroup(cmd)
	if err := proc.Start(cmd); err != nil {
		return nil, err
	}
	a.stop = func(kill bool) {
		if kill {
			proc.Kill(cmd)
		} else {
			proc.Terminate(cmd)
		}
	}
	a.c = acp.New(stdout, stdin, acp.Handlers{Update: a.update, Permission: a.ask})
	go func() {
		<-a.c.Done()
		err := cmd.Wait()
		// What the agent started and left behind goes with it.
		proc.Terminate(cmd)
		a.mu.Lock()
		closed := a.closed
		a.mu.Unlock()
		if err != nil && !closed {
			if tail := strings.TrimSpace(a.stderr.String()); tail != "" {
				err = errors.New(err.Error() + ": " + tail)
			}
		} else {
			err = nil
		}
		a.end(err)
	}()
	if err := a.open(spec); err != nil {
		a.Close()
		// What the agent wrote apart says why it failed, unless it answered why itself.
		var answered *acp.Error
		if tail := strings.TrimSpace(a.stderr.String()); tail != "" && !errors.As(err, &answered) {
			err = errors.New(err.Error() + ": " + tail)
		}
		return nil, err
	}
	go a.run()
	return a, nil
}

func (a *acpChat) open(spec acpSpec) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	init, err := a.c.Initialize(ctx)
	if err != nil {
		return err
	}
	var prompts struct {
		Prompt struct {
			Image bool `json:"image"`
		} `json:"promptCapabilities"`
	}
	_ = json.Unmarshal(init.AgentCapabilities, &prompts)
	a.mu.Lock()
	a.images = prompts.Prompt.Image
	a.mu.Unlock()
	servers := func() []acp.MCPServer {
		return []acp.MCPServer{{Name: "kamar", Command: kamarBinary(), Args: []string{"mcp"}, Env: kamarEnv(spec.Data, spec.Chat)}}
	}
	if spec.Resume != "" {
		var caps struct {
			LoadSession bool `json:"loadSession"`
		}
		_ = json.Unmarshal(init.AgentCapabilities, &caps)
		why := "the agent cannot load a session it had"
		if caps.LoadSession {
			// The agent sends the session's history again, which the thread has already.
			a.mu.Lock()
			a.loading = true
			a.mu.Unlock()
			err := a.c.LoadSession(ctx, spec.Resume, spec.Dir, servers())
			a.mu.Lock()
			a.loading = false
			a.mu.Unlock()
			if err == nil {
				a.session = spec.Resume
				return nil
			}
			why = err.Error()
		}
		// Said once the conversation runs: Host hears nothing of it before.
		a.first = append(a.first, Event{Kind: Notice, Code: NoticeNotResumed, Text: why})
	}
	s, err := a.c.NewSession(ctx, spec.Dir, servers())
	if err != nil {
		return loginNeeded(spec.Provider, init, err)
	}
	a.session = s.ID
	if s.Models != nil {
		var offered []AgentModel
		for _, m := range s.Models.Available {
			offered = append(offered, AgentModel{ID: m.ID, Name: m.Name})
		}
		if line, err := json.Marshal(map[string]any{"type": modelsLine, "models": offered}); err == nil && len(offered) > 0 {
			a.lines = append(a.lines, line)
		}
		a.model = s.Models.Current
		if spec.Model != "" && spec.Model != s.Models.Current {
			if err := a.c.SetModel(ctx, s.ID, spec.Model); err != nil {
				a.first = append(a.first, Event{Kind: Notice, Code: NoticeModelRefused, Text: spec.Model + ": " + err.Error()})
			} else {
				a.model = spec.Model
			}
		}
	}
	return nil
}

func (a *acpChat) update(_ string, u acp.Update) {
	a.mu.Lock()
	if a.loading {
		a.mu.Unlock()
		return
	}
	evs := a.rd.Update(u)
	a.mu.Unlock()
	a.events(evs)
}

// ask has the user answer a permission the agent asks for, as Claude Code's are, unless the conversation's mode lets
// everything through.
func (a *acpChat) ask(ctx context.Context, r acp.PermissionRequest) (string, error) {
	if a.permission == "bypassPermissions" {
		return r.Option("allow_once", "allow_always"), nil
	}
	a.mu.Lock()
	a.asked++
	id := fmt.Sprintf("acp-%d", a.asked)
	answer := make(chan string, 1)
	a.asks[id] = answer
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.asks, id)
		a.mu.Unlock()
	}()
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id, "request": map[string]any{
		"subtype": "can_use_tool", "tool_name": toolName(r.ToolCall), "input": orEmpty(r.ToolCall.RawInput),
		"description": r.ToolCall.Title, "tool_use_id": r.ToolCall.ToolCallID}})
	a.say(line)
	select {
	case decision := <-answer:
		switch decision {
		case agent.AllowAlways:
			return r.Option("allow_always", "allow_once"), nil
		case agent.Allow:
			return r.Option("allow_once", "allow_always"), nil
		case agent.Deny:
			return r.Option("reject_once", "reject_always"), nil
		}
		return "", nil
	case <-ctx.Done():
		return "", nil
	case <-a.done:
		return "", nil
	}
}

// loginNeeded says how to log in to the agent when it refused a session for want of it, which the protocol says with the
// code -32000, or else returns err as it is.
func loginNeeded(provider string, init acp.InitializeResult, err error) error {
	var e *acp.Error
	if !errors.As(err, &e) || e.Code != -32000 {
		return err
	}
	var ways []string
	for _, m := range init.AuthMethods {
		ways = append(ways, m.Name)
	}
	if len(ways) == 0 {
		return fmt.Errorf("%s needs a login on this computer: %w", provider, err)
	}
	return fmt.Errorf("%s needs a login on this computer, as its own command does (%s): %w", provider, strings.Join(ways, "; "), err)
}

func orEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return raw
}

func (a *acpChat) events(evs []Event) {
	for _, e := range evs {
		e.At = time.Now().UTC()
		line, err := json.Marshal(map[string]any{"type": eventLine, "event": e})
		if err == nil {
			a.say(line)
		}
	}
}

// failed says why a prompt failed: what the agent answered, or, when it answered nothing, what it last wrote to stderr.
func (a *acpChat) failed(err error) string {
	why := err.Error()
	var answered *acp.Error
	if tail := strings.TrimSpace(a.stderr.String()); tail != "" && !errors.As(err, &answered) {
		why += ": " + tail
	}
	return why
}

// run sends the prompts one turn at a time.
func (a *acpChat) run() {
	for _, line := range a.lines {
		a.say(line)
	}
	a.events(a.first)
	for {
		select {
		case <-a.done:
			return
		case blocks := <-a.turns:
			init, _ := json.Marshal(map[string]string{"type": "system", "subtype": "init", "session_id": a.session, "model": a.model})
			a.say(init)
			stop, err := a.c.PromptBlocks(context.Background(), a.session, blocks)
			why := ""
			if err != nil {
				stop, why = StopFailed, a.failed(err)
			}
			a.mu.Lock()
			evs := a.rd.End(stop, why)
			a.mu.Unlock()
			a.events(evs)
		}
	}
}

// Write takes a line Host writes to Claude Code: what the user says goes to the agent as a prompt, an answer to a
// permission goes to the request it answers, and an interrupt cancels the turn. The rest has no meaning to an agent of
// the protocol.
func (a *acpChat) Write(line []byte) error {
	var in struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Source struct {
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			} `json:"content"`
		} `json:"message"`
		Request struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
		Response struct {
			ID       string `json:"request_id"`
			Response struct {
				Behavior    string          `json:"behavior"`
				Permissions json.RawMessage `json:"updatedPermissions"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(line, &in); err != nil {
		return err
	}
	switch {
	case in.Type == "user":
		a.mu.Lock()
		images := a.images
		a.mu.Unlock()
		var text []string
		var blocks []acp.ContentBlock
		for _, b := range in.Message.Content {
			switch {
			case b.Type == "text":
				text = append(text, b.Text)
			case b.Type == "image" && images:
				blocks = append(blocks, acp.ContentBlock{Type: "image", MimeType: b.Source.MediaType, Data: b.Source.Data})
			}
		}
		said := strings.Join(text, "\n\n")
		if !images {
			// The agent sees no image: the files are on the disk, and the list does not say it sees them.
			said = strings.ReplaceAll(said, shownAsImage, "")
		}
		select {
		case a.turns <- append(blocks, acp.ContentBlock{Type: "text", Text: said}):
		case <-a.done:
			return ErrNotRunning
		}
	case in.Type == "control_response":
		decision := agent.Deny
		if in.Response.Response.Behavior == "allow" {
			decision = agent.Allow
			if len(in.Response.Response.Permissions) > 0 {
				decision = agent.AllowAlways
			}
		}
		a.answer(in.Response.ID, decision)
	case in.Type == "control_request" && in.Request.Subtype == "interrupt":
		a.answer("", "")
		return a.c.Cancel(a.session)
	}
	return nil
}

// answer gives the request id the user's decision, or cancels every one waiting when id is empty.
func (a *acpChat) answer(id, decision string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for at, ch := range a.asks {
		if id == "" || at == id {
			select {
			case ch <- decision:
			default:
			}
		}
	}
}

func (a *acpChat) Done() <-chan struct{} { return a.done }

func (a *acpChat) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.err
}

// Close ends the agent: its input closes, and what of it is still running after a while is stopped, its children too.
func (a *acpChat) Close() {
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	_ = a.c.Close()
	select {
	case <-a.done:
		return
	case <-time.After(a.grace):
	}
	a.stop(false)
	select {
	case <-a.done:
	case <-time.After(a.grace):
		a.stop(true)
		<-a.done
	}
}

func (a *acpChat) end(err error) {
	a.ended.Do(func() {
		a.mu.Lock()
		a.err = err
		a.mu.Unlock()
		close(a.done)
	})
}

// tailBuffer keeps the last of what a process wrote, for its error.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - 4096; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
