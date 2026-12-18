package acp

import "encoding/json"

// InitializeResult is what the agent says of itself when the connection starts.
type InitializeResult struct {
	ProtocolVersion   int             `json:"protocolVersion"`
	AgentCapabilities json.RawMessage `json:"agentCapabilities,omitempty"`
	AuthMethods       []AuthMethod    `json:"authMethods,omitempty"`
}

// AuthMethod is a way to log in to the agent.
type AuthMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Session is a session the agent opened, with the models it offers when it says them.
type Session struct {
	ID     string  `json:"sessionId"`
	Models *Models `json:"models,omitempty"`
}

// Models are the models a session can use and the one it uses.
type Models struct {
	Available []Model `json:"availableModels"`
	Current   string  `json:"currentModelId"`
}

// Model is one model an agent offers.
type Model struct {
	ID          string `json:"modelId"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// MCPServer is an MCP server, run by its command, that the agent connects to in a session.
type MCPServer struct {
	Name    string        `json:"name"`
	Command string        `json:"command"`
	Args    []string      `json:"args"`
	Env     []EnvVariable `json:"env"`
}

// EnvVariable is a variable of an MCP server's environment.
type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ContentBlock is a piece of what the user or the agent says: text, or an image, as base64 data of its MIME type. kamar
// reads the text the agent says and leaves the rest.
type ContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

// ToolCallContent is a piece of what a tool call produced: content, a diff or a terminal.
type ToolCallContent struct {
	Type    string        `json:"type"`
	Content *ContentBlock `json:"content,omitempty"`
	Path    string        `json:"path,omitempty"`
	OldText *string       `json:"oldText,omitempty"`
	NewText string        `json:"newText,omitempty"`
}

// Update is one update of a session. SessionUpdate says which: agent_message_chunk, agent_thought_chunk,
// user_message_chunk, tool_call, tool_call_update, plan, available_commands_update, current_mode_update and others the
// agent may add, which the fields kamar does not read leave in Raw.
type Update struct {
	SessionUpdate string `json:"sessionUpdate"`

	// Content is a ContentBlock in a chunk and a list of ToolCallContent in a tool call.
	Content json.RawMessage `json:"content,omitempty"`

	ToolCallID string          `json:"toolCallId,omitempty"`
	Title      string          `json:"title,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	Status     string          `json:"status,omitempty"`
	RawInput   json.RawMessage `json:"rawInput,omitempty"`
	RawOutput  json.RawMessage `json:"rawOutput,omitempty"`

	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON keeps the whole update in Raw too.
func (u *Update) UnmarshalJSON(b []byte) error {
	type plain Update
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*u = Update(p)
	u.Raw = append(json.RawMessage(nil), b...)
	return nil
}

// Text is the text of a chunk, or "" when it carries none.
func (u Update) Text() string {
	var c ContentBlock
	if json.Unmarshal(u.Content, &c) != nil {
		return ""
	}
	return c.Text
}

// ToolContent is the content of a tool call or its update.
func (u Update) ToolContent() []ToolCallContent {
	var c []ToolCallContent
	_ = json.Unmarshal(u.Content, &c)
	return c
}

// PermissionRequest is the agent asking the user whether a tool call may go on.
type PermissionRequest struct {
	SessionID string             `json:"sessionId"`
	ToolCall  Update             `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

// PermissionOption is one of the answers the user can give. Kind is allow_once, allow_always, reject_once or
// reject_always.
type PermissionOption struct {
	ID   string `json:"optionId"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Option is the id of the first option of the kind given, or "".
func (r PermissionRequest) Option(kinds ...string) string {
	for _, k := range kinds {
		for _, o := range r.Options {
			if o.Kind == k {
				return o.ID
			}
		}
	}
	return ""
}
