package mcp

import (
	"reflect"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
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
