package chat

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/acp"
	"github.com/17tayyy/kamar/internal/sessionlog"
)

// ACPReader reads the updates of one session of an agent of the Agent Client Protocol into the same events as Reader
// reads Claude Code's lines. The agent sends text and thinking in chunks, which come as deltas and, whole, once
// something else comes.
type ACPReader struct {
	block string
	text  strings.Builder
	// tools are the calls whose result has not come, each with its title.
	tools map[string]string
}

// Update reads the next update of the session.
func (rd *ACPReader) Update(u acp.Update) []Event {
	var evs []Event
	add := func(e Event) { evs = append(evs, e) }
	switch u.SessionUpdate {
	case "agent_message_chunk", "agent_thought_chunk":
		block := Text
		if u.SessionUpdate == "agent_thought_chunk" {
			block = Thinking
		}
		if rd.block != block {
			rd.flush(add)
			rd.block = block
		}
		t := u.Text()
		rd.text.WriteString(t)
		if t != "" {
			add(Event{Kind: Delta, Block: block, Text: t})
		}
	case "tool_call":
		rd.flush(add)
		if rd.tools == nil {
			rd.tools = map[string]string{}
		}
		if _, ok := rd.tools[u.ToolCallID]; !ok {
			rd.tools[u.ToolCallID] = u.Title
			add(Event{Kind: ToolUse, Tool: toolName(u), ToolKind: acpKind(u.Kind), ToolID: u.ToolCallID, Input: u.RawInput})
		}
		if done(u.Status) {
			add(rd.result(u))
		}
	case "tool_call_update":
		rd.flush(add)
		if _, ok := rd.tools[u.ToolCallID]; ok && done(u.Status) {
			add(rd.result(u))
		}
	}
	return evs
}

// End reads the end of the turn, by the stop reason the agent gave, or StopFailed, with why it failed when it did.
func (rd *ACPReader) End(stop, why string) []Event {
	var evs []Event
	add := func(e Event) { evs = append(evs, e) }
	rd.flush(add)
	for _, id := range slices.Sorted(maps.Keys(rd.tools)) {
		add(Event{Kind: ToolResult, ToolID: id, IsError: true})
		delete(rd.tools, id)
	}
	switch stop {
	case StopEndTurn, StopMaxTokens, StopMaxRequests, StopRefusal, StopCancelled:
	default:
		stop = StopFailed
	}
	end := Event{Kind: TurnEnd, Stop: stop, IsError: stop == StopFailed}
	if end.IsError {
		end.Text = sessionlog.Clip(why, 4000)
	}
	add(end)
	return evs
}

func (rd *ACPReader) flush(add func(Event)) {
	if rd.text.Len() > 0 {
		add(Event{Kind: rd.block, Text: rd.text.String()})
	}
	rd.text.Reset()
	rd.block = ""
}

func (rd *ACPReader) result(u acp.Update) Event {
	delete(rd.tools, u.ToolCallID)
	var out []string
	for _, c := range u.ToolContent() {
		switch {
		case c.Content != nil && c.Content.Text != "":
			out = append(out, c.Content.Text)
		case c.Type == "diff":
			out = append(out, c.Path)
		}
	}
	text := strings.Join(out, "\n")
	if text == "" && len(u.RawOutput) > 0 {
		text = sessionlog.Output(u.RawOutput)
		if text == "" {
			text = string(u.RawOutput)
		}
	}
	return Event{Kind: ToolResult, ToolID: u.ToolCallID, Text: sessionlog.Clip(text, maxOutput), IsError: u.Status == "failed"}
}

func done(status string) bool { return status == "completed" || status == "failed" }

// toolName is the name of the MCP tool a call is to, when its input says it, or its title.
func toolName(u acp.Update) string {
	var in struct {
		Server string `json:"server"`
		Tool   string `json:"tool"`
	}
	if json.Unmarshal(u.RawInput, &in) == nil && in.Server != "" && in.Tool != "" {
		return "mcp__" + in.Server + "__" + in.Tool
	}
	if u.Title != "" {
		return u.Title
	}
	return u.Kind
}

func acpKind(k string) string {
	switch k {
	case ToolReads, ToolEdits, ToolSearches, ToolExecutes, ToolFetches, ToolThinks, ToolModes:
		return k
	case "delete", "move":
		return ToolEdits
	}
	return ToolOther
}
