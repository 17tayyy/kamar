package chat

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/acp"
)

func update(t *testing.T, s string) acp.Update {
	t.Helper()
	var u acp.Update
	if err := json.Unmarshal([]byte(s), &u); err != nil {
		t.Fatal(err)
	}
	return u
}

func describe(evs []Event) string {
	var out []string
	for _, e := range evs {
		s := e.Kind
		switch e.Kind {
		case Delta:
			s += "/" + e.Block + ":" + e.Text
		case Text, Thinking:
			s += ":" + e.Text
		case ToolUse:
			s += fmt.Sprintf(":%s:%s:%s:%s", e.ToolID, e.Tool, e.ToolKind, e.Input)
		case ToolResult:
			s += fmt.Sprintf(":%s:%s:%v", e.ToolID, e.Text, e.IsError)
		case TurnEnd:
			s += fmt.Sprintf(":%s:%v", e.Stop, e.IsError)
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func TestACPReaderTurnsUpdatesIntoEvents(t *testing.T) {
	var rd ACPReader
	var evs []Event
	for _, s := range []string{
		`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Look at "}}`,
		`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"the tasks"}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"c1","title":"kamar.list_tasks","kind":"fetch","status":"pending","rawInput":{"server":"kamar","tool":"list_tasks","arguments":{}}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"in_progress"}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"3 tasks"}}]}`,
		`{"sessionUpdate":"tool_call","toolCallId":"c2","title":"Edit main.go","kind":"edit","status":"failed","rawInput":{"path":"main.go"},"content":[{"type":"diff","path":"main.go","newText":"x"}]}`,
		`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"There are "}}`,
		`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"3."}}`,
		`{"sessionUpdate":"plan","entries":[]}`,
	} {
		evs = append(evs, rd.Update(update(t, s))...)
	}
	evs = append(evs, rd.End("end_turn", "")...)
	want := strings.Join([]string{
		"delta/thinking:Look at ",
		"delta/thinking:the tasks",
		"thinking:Look at the tasks",
		`tool_use:c1:mcp__kamar__list_tasks:fetch:{"server":"kamar","tool":"list_tasks","arguments":{}}`,
		"tool_result:c1:3 tasks:false",
		`tool_use:c2:Edit main.go:edit:{"path":"main.go"}`,
		"tool_result:c2:main.go:true",
		"delta/text:There are ",
		"delta/text:3.",
		"text:There are 3.",
		"turn_end:end_turn:false",
	}, "\n")
	if got := describe(evs); got != want {
		t.Fatalf("events =\n%s\nwant\n%s", got, want)
	}
}

func TestACPReaderEndsWhatWasLeftOpen(t *testing.T) {
	var rd ACPReader
	rd.Update(update(t, `{"sessionUpdate":"tool_call","toolCallId":"c1","title":"Run tests","kind":"execute","status":"in_progress"}`))
	rd.Update(update(t, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Running"}}`))
	got := describe(rd.End("something new", ""))
	want := "text:Running\ntool_result:c1::true\nturn_end:failed:true"
	if got != want {
		t.Fatalf("events =\n%s\nwant\n%s", got, want)
	}
	if got := describe(rd.End(StopCancelled, "it was not asked")); got != "turn_end:cancelled:false" {
		t.Fatalf("a second turn = %s", got)
	}
}
