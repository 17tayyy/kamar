package mcp

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/store"
)

func TestARoundSaysWhatEachOfItsAgentsRanWith(t *testing.T) {
	task := agent.Result{Agent: "task", Model: "m", Effort: "high", Tools: []string{"default"}, Denied: []string{"Bash(git push *)"}, MCP: []string{"kamar"}}
	trial := agent.Result{Agent: "trial", Model: "m", Effort: "high", Tools: []string{"default"}}
	review := agent.Result{Agent: "reviewer", Model: "m", Effort: "xhigh", Tools: []string{"default"}, MissingMCP: []string{"dcos"}}
	second := agent.Result{Agent: "reviewer", Model: "m", Effort: "xhigh", Tools: []string{"Read", "Bash"}, MissingMCP: []string{"dcos"}}
	got := harnessOf(factory.Round{Agent: task, Trial: &trial, Review: &factory.Review{Agent: review, Confirm: &second}})
	want := []harnessView{
		{Agent: "task", Model: "m", Effort: "high", Tools: []string{"default"}, Denied: []string{"Bash(git push *)"}, MCP: []string{"kamar"}},
		{Agent: "trial", Model: "m", Effort: "high", Tools: []string{"default"}},
		{Agent: "reviewer", Model: "m", Effort: "xhigh", Tools: []string{"default"}, MissingMCP: []string{"dcos"}},
		{Agent: "confirm", Model: "m", Effort: "xhigh", Tools: []string{"Read", "Bash"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("harness = %+v, want %+v", got, want)
	}
	// A round of before kamar kept them says nothing of them.
	if got := harnessOf(factory.Round{Agent: agent.Result{Turns: 2}}); len(got) != 0 {
		t.Errorf("an old round's harness = %+v", got)
	}
}

func TestATaskWhoseReviewerDidNotFinishIsNotSaidToBeApproved(t *testing.T) {
	s, _ := world(t)
	task, err := s.Store.Add(store.Task{Source: "https://github.com/acme/api", Text: "Never judged"})
	if err != nil {
		t.Fatal(err)
	}
	s.Store.Start(task.ID)
	r, _ := json.Marshal(factory.Report{Commits: []string{"c"}, Rounds: []factory.Round{{Number: 1,
		Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}}, Review: &factory.Review{Agent: agent.Result{Turns: 3}}}}})
	s.Store.Finish(task.ID, store.Failed, r, "the reviewer did not finish: context deadline exceeded")
	var v taskView
	callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, task.ID), &v)
	if rv := v.Rounds[0].Review; rv == nil || rv.Approved || rv.Problem != "the reviewer did not finish" {
		t.Errorf("its review = %+v", rv)
	}
	var lines []taskLine
	callOK(t, s, "list_tasks", `{"state":"failed"}`, &lines)
	if len(lines) != 1 || lines[0].Review != nil || lines[0].GatesPassed == nil {
		t.Errorf("list_tasks = %+v", lines)
	}
}
