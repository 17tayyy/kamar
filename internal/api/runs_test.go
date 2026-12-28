package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/sessionlog"
)

func TestASkillsInstructionsGoWithItsCallWhenTheLogIsReadInParts(t *testing.T) {
	head := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"s-1","name":"Skill","input":{"skill":"greet"}}]}}` + "\n" +
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"s-1","content":"Launching skill: greet"}]}}` + "\n"
	tail := `{"type":"user","isSynthetic":true,"message":{"content":[{"type":"text","text":"# Greet"}]}}` + "\n" +
		`{"type":"user","isMeta":true,"message":{"content":"<system-reminder>x</system-reminder>"}}` + "\n"
	path := filepath.Join(t.TempDir(), "implement-1.jsonl")
	if err := os.WriteFile(path, []byte(head+tail), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := sessionEvents(path, int64(len(head)))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Events) != 1 || st.Events[0].Kind != sessionlog.ToolDetail || st.Events[0].ToolID != "s-1" || st.Events[0].Text != "# Greet" {
		t.Errorf("read from the instructions on: %+v", st.Events)
	}
}
