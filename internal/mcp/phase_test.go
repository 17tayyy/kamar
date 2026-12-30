package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestPhaseOf(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, "runs", "t1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name+".jsonl")
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Minute)
		os.Chtimes(path, at, at)
	}
	check := func(phase string, round int) {
		t.Helper()
		if p, r := phaseOf(data, "t1"); p != phase || r != round {
			t.Errorf("phaseOf = %q, %d; want %q, %d", p, r, phase, round)
		}
	}
	check("setup", 0)
	write("plan-1", `{"type":"assistant"}`+"\n")
	check("setup", 0)
	write("implement-1", `{"type":"assistant","message":{"content":[{"type":"tool_result"}]}}`+"\n")
	check("work", 1)
	write("implement-1", `{"type":"assistant"}`+"\n"+`{"type":"result","subtype":"success"}`+"\n")
	check("gates", 1)
	write("implement-1", `{"type":"result","subtype":"success","is_error":true}`+"\n"+`{"type":"kamar_plan","until":"2026-11-30T14:00:00Z"}`+"\n")
	check("work", 1)
	result := `{"type":"result","subtype":"success"}` + "\n"
	write("implement-1", result+agent.Waits+"\n")
	check("work", 1)
	write("implement-1", result+agent.Waits+"\n"+`{"type":"assistant","parent_tool_use_id":"u1"}`+"\n")
	check("work", 1)
	write("implement-1", result+agent.Waits+"\n"+`{"type":"assistant"}`+"\n"+result)
	check("gates", 1)
	write("implement-1", result+agent.Waits+"\n"+`{"type":"system","subtype":"task_notification"}`+"\n"+agent.Over+"\n")
	check("gates", 1)
	write("verify-1", `{"type":"assistant"}`+"\n")
	check("try", 1)
	write("review-1", "")
	check("review", 1)
	write("implement-2-2", `{"type":"assistant"}`+"\n")
	check("work", 2)
	write("learn", "")
	check("review", 0)
	write("describe", "")
	check("review", 0)
	write("a-run-kamar-does-not-know", "")
	check("setup", 0)
}

func TestARunningTaskSaysUntilWhenItWaitsForThePlan(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	src := t.TempDir()
	task, _ := st.Add(store.Task{Source: src, Text: "Wait"})
	if err := st.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	until := time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)
	r, _ := json.Marshal(factory.Report{Rounds: []factory.Round{{Number: 1, Cut: true}}, PlanWait: until})
	if err := st.Progress(task.ID, r); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	var v struct {
		PlanUntil *time.Time `json:"plan_until"`
	}
	callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &v)
	if v.PlanUntil == nil || !v.PlanUntil.Equal(until) {
		t.Errorf("plan_until = %v", v.PlanUntil)
	}
	r, _ = json.Marshal(factory.Report{Rounds: []factory.Round{{Number: 1}}, PlanWait: until})
	st.Finish(task.ID, store.Failed, r, "stopped")
	v.PlanUntil = nil
	callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &v)
	if v.PlanUntil != nil {
		t.Errorf("a task that no longer runs waits for the plan until %v", v.PlanUntil)
	}
}
