package chat

import (
	"os"
	"strings"
	"testing"
)

// testdata/subagents.jsonl is what Claude Code 2.1.350 wrote, with only the fields kamar reads, as it ran a subagent it
// waited for, and, in another session, one in the background that went on after the turn.
func TestWhatASubagentDoesComesUnderTheCallThatLaunchedIt(t *testing.T) {
	data, err := os.ReadFile("testdata/subagents.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	rd := &Reader{}
	ids := map[string]string{"": "-"}
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		for _, e := range rd.Line([]byte(line)).Events {
			s := e.Kind
			switch e.Kind {
			case ToolUse:
				ids[e.ToolID] = e.Tool + string(rune('0'+len(ids)))
				s += " " + ids[e.ToolID]
				if e.Subagent != nil {
					s += " launches " + e.Subagent.Type + ": " + e.Subagent.Title
				}
			case ToolResult, SubagentEnd:
				s += " " + ids[e.ToolID]
				if e.Background {
					s += " goes on"
				}
				if e.Kind == SubagentEnd {
					s += ": " + e.Text
				}
			}
			if e.Parent != "" {
				s = ids[e.Parent] + " > " + s
			}
			got = append(got, s)
		}
	}
	want := []string{
		"tool_use Agent1 launches general-purpose: Write b.txt via bash",
		"Agent1 > tool_use Bash2",
		"Agent1 > tool_result Bash2",
		"tool_result Agent1",
		"text", "cost", "turn_end",
		"tool_use Agent3 launches general-purpose: Write c.txt with echo",
		"tool_result Agent3 goes on",
		"text", "cost", "turn_end",
		"Agent3 > text",
		"Agent3 > tool_use Bash4",
		"Agent3 > tool_result Bash4",
		"Agent3 > text",
		"subagent_end Agent3: done",
		"tool_use Bash5", "tool_result Bash5", "text", "cost", "turn_end",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestWhatSubagentsDoAtOnceDoesNotMix(t *testing.T) {
	rd := &Reader{}
	var evs []Event
	for _, line := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t-1","name":"Task","input":{"description":"Look","subagent_type":"Explore"}},{"type":"tool_use","id":"k-1","name":"Skill","input":{}}]}}`,
		`{"type":"assistant","parent_tool_use_id":"t-1","message":{"content":[{"type":"tool_use","id":"w-1","name":"Write","input":{}}]}}`,
		`{"type":"control_request","request_id":"p-1","request":{"subtype":"can_use_tool","tool_name":"Write","input":{},"tool_use_id":"w-1"}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"k-1","content":"ok"}]}}`,
		`{"type":"stream_event","parent_tool_use_id":"t-1","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}}`,
		`{"type":"user","parent_tool_use_id":"t-1","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`,
		`{"type":"user","isSynthetic":true,"message":{"content":[{"type":"text","text":"How the skill goes"}]}}`,
		`{"type":"result","subtype":"success","is_error":false}`,
	} {
		evs = append(evs, rd.Line([]byte(line)).Events...)
	}
	if got := strings.Join(kinds(evs), " "); got != "tool_use tool_use tool_use permission tool_result tool_detail cost turn_end" {
		t.Fatalf("events = %s", got)
	}
	if evs[0].Subagent == nil || evs[0].Subagent.Type != "Explore" || evs[1].Subagent != nil {
		t.Errorf("the calls launch %+v and %+v", evs[0].Subagent, evs[1].Subagent)
	}
	if p := evs[3]; p.Parent != "t-1" || p.ToolID != "w-1" {
		t.Errorf("the permission a subagent asks for = %+v", p)
	}
	if d := evs[5]; d.ToolID != "k-1" || d.Parent != "" || d.Text != "How the skill goes" {
		t.Errorf("the skill's instructions = %+v", d)
	}
	if end := evs[7]; end.Stop != StopEndTurn {
		t.Errorf("a subagent the user interrupted ended the turn as %s", end.Stop)
	}
}
