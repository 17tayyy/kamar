// Package acp talks to a coding agent over the Agent Client Protocol: JSON-RPC 2.0 in lines on the agent's stdin and
// stdout, as OpenCode, Gemini CLI and the ACP adapters of other agents speak it. kamar is the client: it opens a
// session, sends prompts, reads the session's updates and answers the agent's permission requests.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
)

// ProtocolVersion is the version of the protocol kamar speaks.
const ProtocolVersion = 1

// Error is an error the agent answered a request with.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("acp: %s (%d)", e.Message, e.Code) }

// ErrClosed is returned by a request the agent did not answer before its output ended.
var ErrClosed = errors.New("acp: the agent closed the connection")

// Handlers are what the client does with what the agent sends by itself. Any may be nil.
type Handlers struct {
	// Update receives each session/update notification, in the order the agent sent them.
	Update func(sessionID string, u Update)
	// Permission answers a session/request_permission request with the id of the option the user picked, or "" when
	// it was cancelled. With no Permission every request is cancelled.
	Permission func(ctx context.Context, r PermissionRequest) (string, error)
}

// Client is a connection to one agent.
type Client struct {
	w  io.Writer
	h  Handlers
	mu sync.Mutex // guards w, next and calls

	next  int64
	calls map[int64]chan message

	done chan struct{}
	err  error

	updates chan func() // keeps updates in order without blocking the reader
	ctx     context.Context
	cancel  context.CancelFunc
	cmd     *exec.Cmd
}

type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *Error           `json:"error,omitempty"`
}

// New starts a client that reads the agent's messages from r and writes its own to w.
func New(r io.Reader, w io.Writer, h Handlers) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{w: w, h: h, calls: map[int64]chan message{}, done: make(chan struct{}), updates: make(chan func(), 1024), ctx: ctx, cancel: cancel}
	go c.deliver()
	go c.read(r)
	return c
}

// Start runs the agent's command and connects to it. Its stderr is left as cmd has it.
func Start(cmd *exec.Cmd, h Handlers) (*Client, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := New(out, in, h)
	c.cmd = cmd
	return c, nil
}

// Done is closed once the agent's output ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close ends the connection, and the agent's process when Start ran it.
func (c *Client) Close() error {
	c.cancel()
	if wc, ok := c.w.(io.Closer); ok {
		_ = wc.Close()
	}
	if c.cmd != nil {
		_ = c.cmd.Process.Kill()
		_ = c.cmd.Wait()
	}
	return nil
}

func (c *Client) deliver() {
	for {
		select {
		case f := <-c.updates:
			f()
		case <-c.done:
			for {
				select {
				case f := <-c.updates:
					f()
				default:
					return
				}
			}
		}
	}
}

func (c *Client) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var m message
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && m.ID != nil:
			go c.serve(m)
		case m.Method != "":
			c.notified(m)
		case m.ID != nil:
			var id int64
			if json.Unmarshal(*m.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.calls[id]
			delete(c.calls, id)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
	c.mu.Lock()
	c.err = sc.Err()
	for id, ch := range c.calls {
		close(ch)
		delete(c.calls, id)
	}
	c.mu.Unlock()
	close(c.done)
}

func (c *Client) notified(m message) {
	if m.Method != "session/update" || c.h.Update == nil {
		return
	}
	var p struct {
		SessionID string `json:"sessionId"`
		Update    Update `json:"update"`
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	c.updates <- func() { c.h.Update(p.SessionID, p.Update) }
}

func (c *Client) serve(m message) {
	switch m.Method {
	case "session/request_permission":
		var r PermissionRequest
		if err := json.Unmarshal(m.Params, &r); err != nil {
			c.reply(*m.ID, nil, &Error{Code: -32602, Message: err.Error()})
			return
		}
		option := ""
		if c.h.Permission != nil {
			o, err := c.h.Permission(c.ctx, r)
			if err != nil {
				c.reply(*m.ID, nil, &Error{Code: -32603, Message: err.Error()})
				return
			}
			option = o
		}
		outcome := map[string]any{"outcome": "cancelled"}
		if option != "" {
			outcome = map[string]any{"outcome": "selected", "optionId": option}
		}
		c.reply(*m.ID, map[string]any{"outcome": outcome}, nil)
	default:
		c.reply(*m.ID, nil, &Error{Code: -32601, Message: "method not found: " + m.Method})
	}
}

func (c *Client) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.w.Write(append(b, '\n'))
	return err
}

func (c *Client) reply(id json.RawMessage, result any, e *Error) {
	m := map[string]any{"jsonrpc": "2.0", "id": id}
	if e != nil {
		m["error"] = e
	} else {
		m["result"] = result
	}
	_ = c.send(m)
}

// Call sends a request and waits for its answer, which it reads into result when that is not nil.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	ch := make(chan message, 1)
	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return ErrClosed
	default:
	}
	c.next++
	id := c.next
	c.calls[id] = ch
	c.mu.Unlock()
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		c.forget(id)
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		if m.Error != nil {
			return m.Error
		}
		if result != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	}
}

func (c *Client) forget(id int64) {
	c.mu.Lock()
	delete(c.calls, id)
	c.mu.Unlock()
}

// Notify sends a notification, which has no answer.
func (c *Client) Notify(method string, params any) error {
	return c.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// Initialize agrees on the protocol with the agent. kamar offers it neither files nor terminals: the agent works on
// the disk itself.
func (c *Client) Initialize(ctx context.Context) (InitializeResult, error) {
	var r InitializeResult
	err := c.Call(ctx, "initialize", map[string]any{
		"protocolVersion": ProtocolVersion,
		"clientCapabilities": map[string]any{
			"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
		"clientInfo": map[string]string{"name": "kamar"},
	}, &r)
	if err == nil && r.ProtocolVersion != 0 && r.ProtocolVersion > ProtocolVersion {
		return r, fmt.Errorf("acp: the agent speaks version %d of the protocol, kamar %d", r.ProtocolVersion, ProtocolVersion)
	}
	return r, err
}

// NewSession opens a session in the folder cwd, with the MCP servers the agent is to connect to.
func (c *Client) NewSession(ctx context.Context, cwd string, servers []MCPServer) (Session, error) {
	if servers == nil {
		servers = []MCPServer{}
	}
	for i := range servers {
		if servers[i].Args == nil {
			servers[i].Args = []string{}
		}
		if servers[i].Env == nil {
			servers[i].Env = []EnvVariable{}
		}
	}
	var s Session
	err := c.Call(ctx, "session/new", map[string]any{"cwd": cwd, "mcpServers": servers}, &s)
	if err == nil && s.ID == "" {
		err = errors.New("acp: the agent opened a session with no id")
	}
	return s, err
}

// LoadSession opens a session the agent had, which sends its history again as updates: they reach Handlers.Update
// before it returns.
func (c *Client) LoadSession(ctx context.Context, id, cwd string, servers []MCPServer) error {
	if servers == nil {
		servers = []MCPServer{}
	}
	if err := c.Call(ctx, "session/load", map[string]any{"sessionId": id, "cwd": cwd, "mcpServers": servers}, nil); err != nil {
		return err
	}
	c.flush()
	return nil
}

// SetModel picks the model of a session, by one of the ids it offered.
func (c *Client) SetModel(ctx context.Context, session, model string) error {
	return c.Call(ctx, "session/set_model", map[string]string{"sessionId": session, "modelId": model}, nil)
}

// Prompt sends what the user says and waits for the turn to end, with the reason it ended. The updates of the turn
// reach Handlers.Update before Prompt returns.
func (c *Client) Prompt(ctx context.Context, session, text string) (string, error) {
	return c.PromptBlocks(ctx, session, []ContentBlock{{Type: "text", Text: text}})
}

// PromptBlocks is Prompt with what the user says in blocks, such as images besides the text, when the agent said in its
// promptCapabilities that it takes them.
func (c *Client) PromptBlocks(ctx context.Context, session string, blocks []ContentBlock) (string, error) {
	var r struct {
		StopReason string `json:"stopReason"`
	}
	err := c.Call(ctx, "session/prompt", map[string]any{
		"sessionId": session,
		"prompt":    blocks,
	}, &r)
	if err != nil {
		return "", err
	}
	c.flush()
	return r.StopReason, nil
}

// flush waits for the updates read so far to be handled.
func (c *Client) flush() {
	ch := make(chan struct{})
	select {
	case c.updates <- func() { close(ch) }:
	case <-c.done:
		return
	}
	select {
	case <-ch:
	case <-c.done:
	}
}

// Cancel asks the agent to stop the session's turn, which then ends with the stop reason cancelled.
func (c *Client) Cancel(session string) error {
	return c.Notify("session/cancel", map[string]string{"sessionId": session})
}
