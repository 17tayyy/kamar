package chat

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestFakeACPAgent is an agent of the Agent Client Protocol for the tests of Host, run as a process of its own.
func TestFakeACPAgent(t *testing.T) {
	if os.Getenv("KAMAR_FAKE_ACP") != "1" {
		t.Skip("run by TestHostTalksWithAnACPAgent")
	}
	in := bufio.NewScanner(os.Stdin)
	send := func(m map[string]any) {
		m["jsonrpc"] = "2.0"
		b, _ := json.Marshal(m)
		fmt.Println(string(b))
	}
	update := func(u map[string]any) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1", "update": u}})
	}
	for in.Scan() {
		var m struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.Unmarshal(in.Bytes(), &m)
		switch m.Method {
		case "initialize":
			send(map[string]any{"id": m.ID, "result": map[string]any{"protocolVersion": 1}})
		case "session/new":
			servers, _ := json.Marshal(m.Params["mcpServers"])
			send(map[string]any{"id": m.ID, "result": map[string]any{"sessionId": "s1",
				"models": map[string]any{"currentModelId": "m1", "availableModels": []any{map[string]any{"modelId": "m1", "name": "M1"}}}}})
			update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "servers " + string(servers)}})
		case "session/prompt":
			prompt, _ := json.Marshal(m.Params["prompt"])
			update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "kamar.list_tasks", "kind": "other", "status": "in_progress",
				"rawInput": map[string]any{"server": "kamar", "tool": "list_tasks"}})
			update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "no tasks"}}}})
			update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "you said " + string(prompt)}})
			send(map[string]any{"id": m.ID, "result": map[string]any{"stopReason": "end_turn"}})
		}
	}
	os.Exit(0)
}

func TestHostTalksWithAnACPAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ACPAgents["fake"] = []string{os.Args[0], "-test.run=^TestFakeACPAgent$"}
	t.Cleanup(func() { delete(ACPAgents, "fake") })
	var mu sync.Mutex
	var evs []Event
	var rd Reader
	starts, session, model := 0, "", ""
	ended := make(chan struct{}, 1)
	h := &Host{Data: t.TempDir(), Env: []string{"KAMAR_FAKE_ACP=1"}, OnLine: func(_ string, line []byte) {
		mu.Lock()
		defer mu.Unlock()
		r := rd.Line(line)
		if r.Starts {
			starts++
			session, model = r.SessionID, r.Model
		}
		for _, e := range r.Events {
			if e.Kind == Delta {
				continue
			}
			evs = append(evs, e)
			if e.Kind == TurnEnd {
				ended <- struct{}{}
			}
		}
	}}
	if err := h.Start("c1", Spec{Provider: "fake"}); err != nil {
		t.Fatal(err)
	}
	defer h.Close("c1")
	if err := h.Say("c1", Message{Text: "list my tasks"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("the turn did not end")
	}
	mu.Lock()
	defer mu.Unlock()
	if starts != 1 || session != "s1" || model != "m1" {
		t.Fatalf("starts %d, session %q, model %q", starts, session, model)
	}
	var got []string
	for _, e := range evs {
		got = append(got, e.Kind+":"+e.ToolID+":"+e.Tool+":"+e.Text+":"+e.Stop)
	}
	self, _ := os.Executable()
	servers, _ := json.Marshal([]any{map[string]any{"name": "kamar", "command": self, "args": []string{"mcp"}, "env": []any{}}})
	want := []string{
		"text:::servers " + string(servers) + ":",
		"tool_use:c1:mcp__kamar__list_tasks::",
		"tool_result:c1::no tasks:",
		`text:::you said [{"text":"list my tasks","type":"text"}]:`,
		"turn_end::::end_turn",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
