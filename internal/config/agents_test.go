package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestWithoutAnAgentsBlockEachAgentRunsAsBefore(t *testing.T) {
	c, err := LoadFile(write(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]AgentRun{
		AgentPlan: {DefaultModel, "medium"}, AgentTask: {DefaultModel, "medium"}, AgentTrial: {DefaultModel, "medium"},
		AgentReviewer: {DefaultModel, "medium"}, AgentLearn: {DefaultModel, "medium"}, AgentNotes: {DefaultModel, "xhigh"},
		AgentLibrarian: {DefaultModel, "low"}, AgentFixNotes: {DefaultModel, "medium"}, AgentBriefs: {DefaultModel, "medium"},
		AgentStrange: {DefaultModel, "medium"},
	}
	runs := c.AgentRuns()
	for _, name := range AgentNames {
		if got := runs.Run(name); got != want[name] {
			t.Errorf("%s runs with %+v, want %+v", name, got, want[name])
		}
		if got := (Agents{}).Of(name); got != want[name] {
			t.Errorf("%s runs with %+v without any config, want %+v", name, got, want[name])
		}
	}
	if DefaultModel != "claude-opus-5-5" {
		t.Errorf("the default model is %s", DefaultModel)
	}
}

func TestTheAgentsBlockSetsEachAgentsModelAndEffort(t *testing.T) {
	c, err := LoadFile(write(t, `
strange:
  model: sonnet
agents:
  task:
    effort: high
  reviewer:
    model: opus
    effort: max
  fix_notes:
    model: haiku
`))
	if err != nil {
		t.Fatal(err)
	}
	runs := c.AgentRuns()
	for name, want := range map[string]AgentRun{
		AgentTask: {DefaultModel, "high"}, AgentReviewer: {"opus", "max"}, AgentPlan: {DefaultModel, "medium"},
		AgentLibrarian: {"sonnet", "low"}, AgentFixNotes: {"haiku", "medium"},
	} {
		if got := runs.Run(name); got != want {
			t.Errorf("%s runs with %+v, want %+v", name, got, want)
		}
	}
	// Saved, the block keeps only what is not the default.
	if got := c.TrimAgents(runs); !reflect.DeepEqual(got, c.Agents) {
		t.Errorf("trimmed %+v, want %+v", got, c.Agents)
	}
	for yaml, want := range map[string]string{
		"agents:\n  task:\n    effort: huge\n":         "effort",
		"agents:\n  plan:\n    model: \"two words\"\n": "model",
	} {
		if _, err := LoadFile(write(t, yaml)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", yaml, err)
		}
	}
}
