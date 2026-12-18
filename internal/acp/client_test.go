package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAgent answers the client as an ACP agent would, with a script of its own for each method.
type fakeAgent struct {
	t   *testing.T
	in  *bufio.Scanner
	out io.Writer
	mu  sync.Mutex
}

func (a *fakeAgent) next() map[string]any {
	a.t.Helper()
	if !a.in.Scan() {
		a.t.Fatal("the client sent nothing more")
	}
	var m map[string]any
	if err := json.Unmarshal(a.in.Bytes(), &m); err != nil {
		a.t.Fatalf("not JSON: %s", a.in.Bytes())
	}
	return m
}

func (a *fakeAgent) send(m map[string]any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	m["jsonrpc"] = "2.0"
	b, _ := json.Marshal(m)
	_, _ = a.out.Write(append(b, '\n'))
}

func connect(t *testing.T, h Handlers) (*Client, *fakeAgent) {
	t.Helper()
	cr, aw := io.Pipe()
	ar, cw := io.Pipe()
	c := New(cr, cw, h)
	t.Cleanup(func() { _ = c.Close(); _ = aw.Close() })
	return c, &fakeAgent{t: t, in: bufio.NewScanner(ar), out: aw}
}

func TestInitializeAndNewSession(t *testing.T) {
	c, a := connect(t, Handlers{})
	go func() {
		m := a.next()
		if m["method"] != "initialize" {
			t.Errorf("method = %v", m["method"])
		}
		p := m["params"].(map[string]any)
		if p["protocolVersion"] != float64(1) {
			t.Errorf("protocolVersion = %v", p["protocolVersion"])
		}
		a.send(map[string]any{"id": m["id"], "result": map[string]any{"protocolVersion": 1, "authMethods": []any{}}})

		m = a.next()
		p = m["params"].(map[string]any)
		servers := p["mcpServers"].([]any)
		s := servers[0].(map[string]any)
		if m["method"] != "session/new" || p["cwd"] != "/work" || s["command"] != "kamar" || len(s["env"].([]any)) != 0 {
			t.Errorf("session/new = %v", m)
		}
		a.send(map[string]any{"id": m["id"], "result": map[string]any{"sessionId": "s1", "models": map[string]any{
			"currentModelId":  "gpt-5",
			"availableModels": []any{map[string]any{"modelId": "gpt-5", "name": "GPT-5"}, map[string]any{"modelId": "o3", "name": "o3"}},
		}}})
	}()
	ctx := context.Background()
	r, err := c.Initialize(ctx)
	if err != nil || r.ProtocolVersion != 1 {
		t.Fatalf("Initialize = %+v, %v", r, err)
	}
	s, err := c.NewSession(ctx, "/work", []MCPServer{{Name: "kamar", Command: "kamar", Args: []string{"mcp"}}})
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "s1" || s.Models == nil || s.Models.Current != "gpt-5" || len(s.Models.Available) != 2 || s.Models.Available[1].ID != "o3" {
		t.Fatalf("session = %+v", s)
	}
}

func TestPromptDeliversUpdatesInOrderBeforeItReturns(t *testing.T) {
	var mu sync.Mutex
	var got []string
	c, a := connect(t, Handlers{Update: func(session string, u Update) {
		mu.Lock()
		defer mu.Unlock()
		if session != "s1" {
			t.Errorf("session = %q", session)
		}
		switch u.SessionUpdate {
		case "agent_message_chunk", "agent_thought_chunk":
			got = append(got, u.SessionUpdate+":"+u.Text())
		case "tool_call":
			got = append(got, "tool_call:"+u.ToolCallID+":"+u.Kind+":"+string(u.RawInput))
		case "tool_call_update":
			got = append(got, "tool_call_update:"+u.ToolCallID+":"+u.Status+":"+u.ToolContent()[0].Content.Text)
		default:
			got = append(got, u.SessionUpdate+":"+string(u.Raw))
		}
	}})
	go func() {
		m := a.next()
		p := m["params"].(map[string]any)
		prompt := p["prompt"].([]any)[0].(map[string]any)
		if m["method"] != "session/prompt" || prompt["type"] != "text" || prompt["text"] != "hi" {
			t.Errorf("prompt = %v", m)
		}
		update := func(u map[string]any) {
			a.send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1", "update": u}})
		}
		update(map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "hmm"}})
		update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "List tasks", "kind": "fetch", "status": "pending", "rawInput": map[string]any{"q": 1}})
		update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed", "content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "3 tasks"}}}})
		update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Hello"}})
		update(map[string]any{"sessionUpdate": "plan", "entries": []any{}})
		a.send(map[string]any{"id": m["id"], "result": map[string]any{"stopReason": "end_turn"}})
	}()
	stop, err := c.Prompt(context.Background(), "s1", "hi")
	if err != nil || stop != "end_turn" {
		t.Fatalf("Prompt = %q, %v", stop, err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{
		"agent_thought_chunk:hmm",
		`tool_call:t1:fetch:{"q":1}`,
		"tool_call_update:t1:completed:3 tasks",
		"agent_message_chunk:Hello",
		`plan:{"entries":[],"sessionUpdate":"plan"}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("updates =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPermissionIsAnsweredWithTheOptionPicked(t *testing.T) {
	c, a := connect(t, Handlers{Permission: func(_ context.Context, r PermissionRequest) (string, error) {
		if r.SessionID != "s1" || r.ToolCall.ToolCallID != "t1" || r.ToolCall.Title != "rm -rf build" {
			t.Errorf("request = %+v", r)
		}
		return r.Option("allow_once"), nil
	}})
	_ = c
	a.send(map[string]any{"id": 7, "method": "session/request_permission", "params": map[string]any{
		"sessionId": "s1",
		"toolCall":  map[string]any{"toolCallId": "t1", "title": "rm -rf build", "kind": "execute"},
		"options": []any{
			map[string]any{"optionId": "always", "name": "Always", "kind": "allow_always"},
			map[string]any{"optionId": "once", "name": "Allow", "kind": "allow_once"},
			map[string]any{"optionId": "no", "name": "Reject", "kind": "reject_once"},
		},
	}})
	m := a.next()
	if m["id"] != float64(7) {
		t.Fatalf("reply = %v", m)
	}
	outcome := m["result"].(map[string]any)["outcome"].(map[string]any)
	if outcome["outcome"] != "selected" || outcome["optionId"] != "once" {
		t.Fatalf("outcome = %v", outcome)
	}
}

func TestPermissionWithNoAnswerIsCancelled(t *testing.T) {
	_, a := connect(t, Handlers{})
	a.send(map[string]any{"id": "p1", "method": "session/request_permission", "params": map[string]any{
		"sessionId": "s1", "toolCall": map[string]any{"toolCallId": "t1"}, "options": []any{},
	}})
	m := a.next()
	outcome := m["result"].(map[string]any)["outcome"].(map[string]any)
	if m["id"] != "p1" || outcome["outcome"] != "cancelled" {
		t.Fatalf("reply = %v", m)
	}
}

func TestUnknownRequestOfTheAgentIsMethodNotFound(t *testing.T) {
	_, a := connect(t, Handlers{})
	a.send(map[string]any{"id": 3, "method": "fs/read_text_file", "params": map[string]any{"path": "/etc/passwd"}})
	m := a.next()
	e, _ := m["error"].(map[string]any)
	if e == nil || e["code"] != float64(-32601) {
		t.Fatalf("reply = %v", m)
	}
}

func TestErrorOfTheAgentAndCancel(t *testing.T) {
	c, a := connect(t, Handlers{})
	go func() {
		m := a.next()
		a.send(map[string]any{"id": m["id"], "error": map[string]any{"code": -32000, "message": "auth required"}})
		m = a.next()
		if m["method"] != "session/cancel" || m["id"] != nil || m["params"].(map[string]any)["sessionId"] != "s1" {
			t.Errorf("cancel = %v", m)
		}
		a.send(map[string]any{"id": 99, "result": nil}) // an answer to nothing is left alone
	}()
	_, err := c.NewSession(context.Background(), "/w", nil)
	var e *Error
	if !errors.As(err, &e) || e.Code != -32000 || e.Message != "auth required" {
		t.Fatalf("err = %v", err)
	}
	if err := c.Cancel("s1"); err != nil {
		t.Fatal(err)
	}
}

func TestRequestFailsWhenTheAgentGoesAway(t *testing.T) {
	cr, aw := io.Pipe()
	ar, cw := io.Pipe()
	c := New(cr, cw, Handlers{})
	defer c.Close()
	go func() {
		_, _ = bufio.NewReader(ar).ReadString('\n')
		_ = aw.Close()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Prompt(ctx, "s1", "hi"); !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v", err)
	}
	<-c.Done()
	if err := c.Call(ctx, "x", nil, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("after done: %v", err)
	}
}
