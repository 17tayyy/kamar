package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

// texts runs a tool as the server's session and returns each text of its result.
func texts(t *testing.T, s *Server, name, args string) []string {
	t.Helper()
	got := serve(t, s, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args))
	if len(got) != 1 || got[0].Error != nil {
		t.Fatalf("%s: %+v", name, got)
	}
	var r struct {
		Content []struct{ Text string }
		IsError bool
	}
	if err := json.Unmarshal(got[0].Result, &r); err != nil || r.IsError || len(r.Content) == 0 {
		t.Fatalf("%s: %s", name, got[0].Result)
	}
	var out []string
	for _, c := range r.Content {
		out = append(out, c.Text)
	}
	return out
}

func TestTheToolsThatHandATaskOverRemindToStartAWatchOnlyWithoutOne(t *testing.T) {
	for _, running := range []bool{false, true} {
		s, ids := world(t)
		s.Session = "session-a"
		var asked []string
		s.Watching = func(session string) bool { asked = append(asked, session); return running }
		waiting := waitingOn(t, s, store.Waiting, farewell, "")
		added, _ := s.Store.Add(store.Task{Source: src, Text: "Wait in the backlog", State: store.Backlog})
		calls := []struct{ name, args string }{
			{"add_task", `{"repo":"api","task":"Add a pager"}`},
			{"start_task", fmt.Sprintf(`{"id":%q}`, added.ID)},
			{"answer_task", fmt.Sprintf(`{"id":%q,"option":2}`, waiting)},
			{"follow", fmt.Sprintf(`{"task":%q}`, ids["running"])},
		}
		for _, c := range calls {
			got := texts(t, s, c.name, c.args)
			reminded := len(got) == 2 && got[1] == WatchReminder
			if reminded == running || (running && len(got) != 1) {
				t.Errorf("%s with a watch running %v: %q", c.name, running, got)
			}
			if !json.Valid([]byte(got[0])) {
				t.Errorf("%s: its result is not JSON any more: %q", c.name, got[0])
			}
		}
		if got := texts(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, added.ID)); len(got) != 1 {
			t.Errorf("get_task reminds: %q", got)
		}
		if len(asked) != len(calls) || slices.ContainsFunc(asked, func(s string) bool { return s != "session-a" }) {
			t.Errorf("asked whether these sessions watch: %v", asked)
		}
	}
}

func TestNoReminderOutsideASessionOrWhenTheToolFails(t *testing.T) {
	s, _ := world(t)
	s.Watching = func(string) bool { return false }
	if got := texts(t, s, "add_task", `{"repo":"api","task":"Add a pager"}`); len(got) != 1 {
		t.Errorf("add_task outside a Claude Code session: %q", got)
	}
	s.Session = "session-a"
	if text, failed := call(t, s, "start_task", `{"id":"nope"}`); !failed || strings.Contains(text, "kamar watch") {
		t.Errorf("start_task of no task: %q", text)
	}
}

func TestTheBridgedAnswerOfTheServerGetsTheReminder(t *testing.T) {
	answer := []byte(`{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"{\"id\":\"abc\"}"}],"isError":false,"resultType":"complete"}}`)
	request := func(name string) []byte {
		return []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, name))
	}
	for _, name := range []string{"add_task", "start_task", "answer_task", "follow", "investigate_error"} {
		got := RemindWatch(request(name), answer, func() bool { return false })
		var r struct {
			ID     int `json:"id"`
			Result struct {
				Content    []struct{ Type, Text string }
				ResultType string `json:"resultType"`
			}
		}
		if err := json.Unmarshal(got, &r); err != nil || r.ID != 7 || r.Result.ResultType != "complete" || len(r.Result.Content) != 2 ||
			r.Result.Content[0].Text != `{"id":"abc"}` || r.Result.Content[1] != (struct{ Type, Text string }{"text", WatchReminder}) {
			t.Errorf("%s without a watch: %s", name, got)
		}
		if got := RemindWatch(request(name), answer, func() bool { return true }); string(got) != string(answer) {
			t.Errorf("%s with a watch: %s", name, got)
		}
	}
	if got := RemindWatch(request("get_task"), answer, func() bool { return false }); string(got) != string(answer) {
		t.Errorf("get_task: %s", got)
	}
	failed := []byte(`{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"no such task"}],"isError":true}}`)
	if got := RemindWatch(request("start_task"), failed, func() bool { return false }); string(got) != string(failed) {
		t.Errorf("a failed start_task: %s", got)
	}
}

func TestAnsweringAPullDecisionRemindsOnlyWhenItHandsATaskOver(t *testing.T) {
	s, ids := world(t)
	s.Session = "session-a"
	s.Watching = func(string) bool { return false }
	task := ""
	s.AnswerPull = func(_ context.Context, repo string, number int, id string, option int, note string) (store.PullAnswer, error) {
		return store.PullAnswer{Repo: repo, Number: number, ID: id, Choice: store.AnswerChange, Task: task}, nil
	}
	args := `{"repo":"acme/api","number":8,"id":"d1","option":2}`
	if got := texts(t, s, "answer_pull_decision", args); len(got) != 1 {
		t.Errorf("a decision that hands no task over reminds: %q", got)
	}
	task = ids["done"]
	if got := texts(t, s, "answer_pull_decision", args); len(got) != 2 || got[1] != WatchReminder {
		t.Errorf("a decision that has a task change it: %q", got)
	}

	request := []byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"answer_pull_decision","arguments":{}}}`)
	without := []byte(`{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"{\"answered\":\"keep\"}"}]}}`)
	if got := RemindWatch(request, without, func() bool { return false }); string(got) != string(without) {
		t.Errorf("bridged, without a task: %s", got)
	}
	with := []byte(`{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"{\"answered\":\"change\",\"task\":\"abc\"}"}]}}`)
	if got := RemindWatch(request, with, func() bool { return false }); !strings.Contains(string(got), "no kamar watch running") {
		t.Errorf("bridged, with a task: %s", got)
	}
}
