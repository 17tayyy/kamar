package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestAClaudeCodeSessionHandsWorkToKamarThroughItsServer(t *testing.T) {
	k := setup(t)
	if code, _ := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != http.StatusUnauthorized {
		t.Errorf("an unpaired session reaches kamar's tools: %d", code)
	}
	k.pair()
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	if !strings.Contains(body, `"instructions"`) {
		t.Errorf("initialize = %s", body)
	}
	if code, _ := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Errorf("a notification gets %d, not 202", code)
	}
	_, body = k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"protocolVersion":"2025-11-25"}}`)
	if !strings.Contains(body, `"add_task"`) || strings.Contains(body, `"propose"`) {
		t.Errorf("the user's own tools, not Strange's: %s", body)
	}
	_, body = k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"protocolVersion":"2025-11-25","name":"add_task","arguments":{"repo":"api","task":"Fix the flaky test","issue":"ENG-12"}}}`)
	if !strings.Contains(body, `\"state\":\"backlog\"`) {
		t.Fatalf("add_task = %s", body)
	}
	tasks, _ := k.s.Store.List(10)
	if len(tasks) != 1 || tasks[0].Issue != "ENG-12" || tasks[0].Source != "/code/api" {
		t.Errorf("the task kamar keeps: %+v", tasks)
	}
}

func TestTheServerKnowsTheClaudeCodeSessionThatQueuesATask(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"add_task","arguments":{"repo":"api","task":"Fix it"}}}`,
		"Kamar-Session", "session-a")
	if !strings.Contains(body, `\"state\":\"backlog\"`) {
		t.Fatalf("add_task = %s", body)
	}
	tasks, _ := k.s.Store.List(10)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %+v", tasks)
	}
	if got, _ := k.s.Store.Followers(tasks[0].ID); len(got) != 1 || got[0] != "session-a" {
		t.Errorf("the sessions that follow it = %v", got)
	}
	_, body = k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"following","arguments":{}}}`)
	if !strings.Contains(body, "not a Claude Code session") {
		t.Errorf("following without a session = %s", body)
	}
}
