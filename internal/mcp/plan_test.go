package mcp

import (
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheUserAnswersATaskWhosePlannerWaits(t *testing.T) {
	waits := factory.Report{Plan: &factory.Plan{Verdict: factory.PlanDecision, Questions: []string{"Which?"}, Waited: true},
		Question: "1. Which?"}
	if err := canGoOn(store.Task{ID: "t1", State: store.Waiting, Plan: true}, waits, ""); err != nil {
		t.Errorf("a task whose planner waits cannot be answered: %v", err)
	}
	if err := canGoOn(store.Task{ID: "t2", State: store.Waiting}, waits, ""); err == nil || !strings.Contains(err.Error(), "never got to work") {
		t.Errorf("a task without a planner nor an agent's session: %v", err)
	}
}
