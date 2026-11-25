package mcp

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
	write("verify-1", `{"type":"assistant"}`+"\n")
	check("try", 1)
	write("review-1", "")
	check("review", 1)
	write("implement-2-2", `{"type":"assistant"}`+"\n")
	check("work", 2)
	write("learn", "")
	check("review", 0)
}
