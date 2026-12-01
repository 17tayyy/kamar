package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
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

func TestOnlyTheToolsThatWriteTellTheAppsSomethingChanged(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var list struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations map[string]any
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	var reads []string
	for _, tool := range list.Result.Tools {
		if tool.Annotations["readOnlyHint"] == true {
			reads = append(reads, tool.Name)
		}
	}
	if !slices.Contains(reads, "status") || !slices.Contains(reads, "get_task") || slices.Contains(reads, "add_task") {
		t.Fatalf("the tools that only read = %v", reads)
	}
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	changed := func(within time.Duration) int {
		n := 0
		for {
			select {
			case e := <-events:
				if e.Type == "changed" {
					n++
				}
			case <-time.After(within):
				return n
			}
		}
	}
	for _, name := range reads {
		k.do("POST", "/api/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, name))
		if n := changed(20 * time.Millisecond); n != 0 {
			t.Errorf("%s only reads, and told the apps something changed %d times", name, n)
		}
	}
	k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"add_task","arguments":{"repo":"api","task":"Fix it"}}}`)
	if n := changed(500 * time.Millisecond); n != 1 {
		t.Errorf("add_task told the apps something changed %d times, not once", n)
	}
	k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"set_setting","arguments":{"key":"learn_notes","value":4}}}`)
	if n := changed(500 * time.Millisecond); n != 1 || k.s.Config.Get().LearnNotes != 4 {
		t.Errorf("set_setting told the apps something changed %d times, not once, and learn_notes is %d", n, k.s.Config.Get().LearnNotes)
	}
}
