package sessionlog

import "encoding/json"

// PermissionAsked is a permission Claude Code asks for: a use of a tool, with what it would change for good to let it
// through without asking again.
type PermissionAsked struct {
	ID          string            `json:"id"`
	Tool        string            `json:"tool"`
	Input       json.RawMessage   `json:"input,omitempty"`
	Description string            `json:"description,omitempty"`
	Suggestions []json.RawMessage `json:"suggestions,omitempty"`
	ToolUseID   string            `json:"tool_use_id,omitempty"`
	BlockedPath string            `json:"blocked_path,omitempty"`
}

// askedPermission reads the permission a control request asks for, or says the line is no such request.
func askedPermission(line []byte) (PermissionAsked, bool) {
	var e struct {
		Type    string `json:"type"`
		ID      string `json:"request_id"`
		Request struct {
			Subtype     string            `json:"subtype"`
			Tool        string            `json:"tool_name"`
			Input       json.RawMessage   `json:"input"`
			Description string            `json:"description"`
			Suggestions []json.RawMessage `json:"permission_suggestions"`
			ToolUseID   string            `json:"tool_use_id"`
			BlockedPath string            `json:"blocked_path"`
		} `json:"request"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "control_request" || e.Request.Subtype != "can_use_tool" || e.ID == "" {
		return PermissionAsked{}, false
	}
	r := e.Request
	return PermissionAsked{ID: e.ID, Tool: r.Tool, Input: r.Input, Description: r.Description, Suggestions: r.Suggestions,
		ToolUseID: r.ToolUseID, BlockedPath: r.BlockedPath}, true
}
