package sessionlog

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// read is what the lines of one Claude Code say, an event a line, without when each came.
func read(rd *Reader, lines ...string) []string {
	var out []string
	for _, line := range lines {
		for _, e := range rd.Line([]byte(line)).Events {
			out = append(out, strings.TrimRight(strings.Join([]string{e.Kind, e.Tool + e.ToolID, e.Parent, e.Code + e.Stop, e.Text}, "|"), "|"))
		}
	}
	return out
}

func TestALogReadsAsTheEventsOfItsSession(t *testing.T) {
	got := read(&Reader{},
		`{"type":"system","subtype":"init","session_id":"s-1","model":"opus"}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Lo"}}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"Looking"},{"type":"tool_use","id":"b-1","name":"Bash","input":{"command":"ls"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b-1","content":[{"type":"text","text":"a.go"},{"type":"image"}]}]}}`,
		`{"type":"result","subtype":"success","result":"done","total_cost_usd":0.5,"usage":{"input_tokens":3}}`,
	)
	want := []string{"delta||||Lo", "thinking||||hm", "text||||Looking", "tool_use|Bashb-1", "tool_result|b-1|||a.go\n[image]", "cost", "turn_end|||end_turn"}
	if !slices.Equal(got, want) {
		t.Errorf("the log reads as\n%q, not\n%q", got, want)
	}
}

func TestWhatASubagentAndASkillDidGoesWithTheCallThatStartedIt(t *testing.T) {
	rd := &Reader{}
	got := read(rd,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a-1","name":"Agent","input":{"subagent_type":"Explore","description":"look","run_in_background":true}}]}}`,
		`{"type":"assistant","parent_tool_use_id":"a-1","message":{"content":[{"type":"tool_use","id":"s-1","name":"Skill","input":{"skill":"greet"}}]}}`,
		`{"type":"user","parent_tool_use_id":"a-1","message":{"content":[{"type":"tool_result","tool_use_id":"s-1","content":"Launching"}]}}`,
		`{"type":"user","parent_tool_use_id":"a-1","message":{"content":[{"type":"text","text":"# Greet"}]}}`,
		`{"type":"user","isMeta":true,"message":{"content":"<system-reminder>x</system-reminder>"}}`,
	)
	want := []string{"tool_use|Agenta-1", "tool_use|Skills-1|a-1", "tool_result|s-1|a-1||Launching", "tool_detail|s-1|a-1||# Greet"}
	if !slices.Equal(got, want) {
		t.Errorf("the log reads as\n%q, not\n%q", got, want)
	}
	if !(len(rd.background) > 0) {
		t.Error("the subagent is not in the background")
	}
	if got := read(rd, `{"type":"system","subtype":"task_notification","tool_use_id":"a-1","status":"completed","summary":"found it"}`); !slices.Equal(got, []string{"subagent_end|a-1|||found it"}) || (len(rd.background) > 0) {
		t.Errorf("once it ended the log reads as %q, in the background %v", got, (len(rd.background) > 0))
	}
}

func TestHowATurnEndedIsSaidInOneWord(t *testing.T) {
	const cut = `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`
	for _, c := range []struct{ before, result, want string }{
		{"", `"subtype":"success"`, StopEndTurn},
		{"", `"subtype":"success","stop_reason":"max_tokens"`, StopMaxTokens},
		{"", `"subtype":"error_max_turns","is_error":true`, StopMaxRequests},
		{"", `"subtype":"error_during_execution","is_error":true`, StopFailed},
		{"", `"subtype":"error_during_execution","terminal_reason":"aborted_streaming"`, StopCancelled},
		{cut, `"subtype":"error_during_execution","is_error":true`, StopCancelled},
	} {
		rd := &Reader{}
		rd.Line([]byte(c.before))
		evs := rd.Line(fmt.Appendf(nil, `{"type":"result",%s}`, c.result)).Events
		if got := evs[len(evs)-1].Stop; got != c.want {
			t.Errorf("%s ends as %s, not %s", c.result, got, c.want)
		}
	}
}
