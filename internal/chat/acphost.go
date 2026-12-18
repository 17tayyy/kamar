package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/acp"
)

// ACPAgents are the commands that run the providers kamar talks with over the Agent Client Protocol, by provider.
var ACPAgents = map[string][]string{
	"codex":    {"npx", "-y", "@zed-industries/codex-acp"},
	"opencode": {"opencode", "acp"},
	"gemini":   {"gemini", "--experimental-acp"},
}

// eventLine is a line of kamar's own that carries an event read from a provider other than Claude Code.
const eventLine = "kamar_event"

// session is a conversation's agent as Host runs it: Claude Code, or an agent of the Agent Client Protocol.
type session interface {
	Write(line []byte) error
	Done() <-chan struct{}
	Err() error
	Close()
}

// acpChat runs a conversation with an agent of the Agent Client Protocol, taking the lines Host writes to Claude Code
// and saying what the agent does in lines Reader reads.
type acpChat struct {
	c     *acp.Client
	say   func([]byte)
	model string

	mu      sync.Mutex
	session string
	rd      ACPReader
	turns   chan string
	err     error
	done    chan struct{}
	closing sync.Once
}

// startACP starts the provider's agent in dir, with kamar's MCP server, and the session of the conversation.
func startACP(provider, dir, model string, env []string, say func([]byte)) (*acpChat, error) {
	argv, ok := ACPAgents[provider]
	if !ok {
		return nil, fmt.Errorf("kamar talks with no provider %q", provider)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	a := &acpChat{say: say, model: model, turns: make(chan string, 64), done: make(chan struct{})}
	c, err := acp.Start(cmd, acp.Handlers{
		Update: func(_ string, u acp.Update) {
			a.mu.Lock()
			evs := a.rd.Update(u)
			a.mu.Unlock()
			a.events(evs)
		},
		// kamar does not ask the user yet for what an agent of the protocol wants to do: it says no.
		Permission: func(_ context.Context, r acp.PermissionRequest) (string, error) {
			return r.Option("reject_once", "reject_always"), nil
		},
	})
	if err != nil {
		return nil, err
	}
	a.c = c
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	self, _ := os.Executable()
	if _, err = c.Initialize(ctx); err == nil {
		var s acp.Session
		s, err = c.NewSession(ctx, dir, []acp.MCPServer{{Name: "kamar", Command: self, Args: []string{"mcp"}}})
		a.session = s.ID
		if err == nil && model != "" && s.Models != nil && s.Models.Current != model {
			if c.SetModel(ctx, s.ID, model) != nil {
				a.model = s.Models.Current
			}
		} else if s.Models != nil && model == "" {
			a.model = s.Models.Current
		}
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	go a.run()
	go func() {
		<-c.Done()
		a.close(nil)
	}()
	return a, nil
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

// run sends the prompts one turn at a time.
func (a *acpChat) run() {
	for {
		select {
		case <-a.done:
			return
		case text := <-a.turns:
			init, _ := json.Marshal(map[string]string{"type": "system", "subtype": "init", "session_id": a.session, "model": a.model})
			a.say(init)
			stop, err := a.c.Prompt(context.Background(), a.session, text)
			if err != nil {
				stop = StopFailed
			}
			a.mu.Lock()
			evs := a.rd.End(stop)
			a.mu.Unlock()
			a.events(evs)
		}
	}
}

// Write takes a line Host writes to Claude Code: what the user says goes to the agent as a prompt, and an interrupt
// cancels the turn. The rest has no meaning to an agent of the protocol.
func (a *acpChat) Write(line []byte) error {
	var in struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
		Request struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
	}
	if err := json.Unmarshal(line, &in); err != nil {
		return err
	}
	switch {
	case in.Type == "user":
		var text []string
		for _, b := range in.Message.Content {
			if b.Type == "text" {
				text = append(text, b.Text)
			}
		}
		select {
		case a.turns <- strings.Join(text, "\n\n"):
		case <-a.done:
			return ErrNotRunning
		}
	case in.Type == "control_request" && in.Request.Subtype == "interrupt":
		return a.c.Cancel(a.session)
	}
	return nil
}

func (a *acpChat) Done() <-chan struct{} { return a.done }

func (a *acpChat) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.err
}

func (a *acpChat) Close() { a.close(nil) }

func (a *acpChat) close(err error) {
	a.closing.Do(func() {
		a.mu.Lock()
		a.err = err
		a.mu.Unlock()
		_ = a.c.Close()
		close(a.done)
	})
}
