package chat

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
)

// The kinds of events of a conversation. Delta and State are shown live and never kept.
const (
	User             = "user"
	Text             = "text"
	Thinking         = "thinking"
	ToolUse          = "tool_use"
	ToolResult       = "tool_result"
	Permission       = "permission"
	PermissionAnswer = "permission_answer"
	Cost             = "cost"
	TurnEnd          = "turn_end"
	Notice           = "notice"
	// FilesChanged says which files the turn changed in the conversation's worktree, just before the turn ends.
	FilesChanged = "files_changed"
	// SubagentEnd says a subagent that went on in the background, after the call that launched it, ended.
	SubagentEnd = "subagent_end"
	// ToolDetail is more of a call to a tool that came apart from its result, such as the instructions of a skill.
	ToolDetail = "tool_detail"
	// Git says what kamar did with the conversation's worktree or its pull request, as the user asked, by code.
	Git   = "git"
	Delta = "delta"
	State = "state"
)

// The codes of the git events: what kamar did with a conversation's worktree and pull request, with what in Git, and
// what it could not do, with why in Text.
const (
	// GitCommitted says it committed what the worktree held: SHA and Subject.
	GitCommitted    = "committed"
	GitCommitFailed = "commit_failed"
	// GitPushed says it pushed the Branch at SHA.
	GitPushed     = "pushed"
	GitPushFailed = "push_failed"
	// GitOpened says it opened the draft pull request Number of Repo, at URL, from Branch.
	GitOpened     = "pr_opened"
	GitOpenFailed = "pr_failed"
	// GitReady says it marked the draft pull request Number of Repo, at URL, ready for review, for its checks to run.
	GitReady = "ready"
	// GitMerged says it merged the pull request Number of Repo, at URL.
	GitMerged      = "merged"
	GitMergeFailed = "merge_failed"
)

// GitDone is what a git event is about: the commit made, the branch pushed, or the pull request opened or merged.
type GitDone struct {
	SHA     string `json:"sha,omitempty"`
	Subject string `json:"subject,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Number  int    `json:"number,omitempty"`
	URL     string `json:"url,omitempty"`
}

// The notices kamar adds to a conversation, by code, for the apps to say in the user's language.
const (
	// NoticeEnded says Claude Code ended in the middle of a turn, with why in Text.
	NoticeEnded = "ended"
	// NoticeRestarted says kamar serve restarted in the middle of a turn.
	NoticeRestarted = "restarted"
	// NoticeNotStarted says the computer did not start the conversation's Claude Code, with why in Text when it said.
	NoticeNotStarted = "not_started"
	// NoticeLost says the computer it ran on went off, so it can only go on on kamar's server.
	NoticeLost = "lost"
	// NoticeInterrupted says Claude Code stopped the turn, as the user asked.
	NoticeInterrupted = "interrupted"
	// NoticeNoFiles says the files of a message did not reach the computer, whose kamar worker takes none yet, with
	// their names in Text.
	NoticeNoFiles = "no_files"
	// NoticeWorktreeKept says the conversation was archived and its worktree stays, with what it holds in Worktree.
	NoticeWorktreeKept = "worktree_kept"
	// NoticeModelKept says Claude Code did not take the model or the effort the user picked, with why in Text.
	NoticeModelKept = "model_kept"
	// NoticeModeKept says Claude Code did not take the permission mode the user picked, with why in Text.
	NoticeModeKept = "mode_kept"
	// NoticeModelRefused says an agent of the Agent Client Protocol did not take the model the conversation started with,
	// and goes on with its own, with the model and why in Text.
	NoticeModelRefused = "model_refused"
	// NoticeNotResumed says the agent started a new session, as it could not go on with the one it had, with why in Text.
	NoticeNotResumed = "not_resumed"
)

// Why a turn ended, as a turn_end's Stop says it: the stop reasons of the Agent Client Protocol, and StopFailed.
const (
	StopEndTurn     = "end_turn"
	StopMaxTokens   = "max_tokens"
	StopMaxRequests = "max_turn_requests"
	StopRefusal     = "refusal"
	StopCancelled   = "cancelled"
	StopFailed      = "failed"
)

// What a tool does, whatever the provider calls it: the kinds of tools of the Agent Client Protocol.
const (
	ToolReads    = "read"
	ToolEdits    = "edit"
	ToolSearches = "search"
	ToolExecutes = "execute"
	ToolFetches  = "fetch"
	ToolThinks   = "think"
	ToolModes    = "switch_mode"
	ToolOther    = "other"
)

// Event is something that happened in a conversation, as kamar keeps and shows it.
type Event struct {
	Seq  int64     `json:"seq,omitempty"`
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	Text string    `json:"text,omitempty"`
	// Files are the files the user attached to what they said.
	Files []File `json:"files,omitempty"`
	// Block is what a delta adds to: text or thinking; After is the seq of the latest kept event when it came.
	Block string `json:"block,omitempty"`
	After int64  `json:"after,omitempty"`
	// Tool, ToolID and Input are a call to a tool, and ToolKind what the tool does; a result names the call by ToolID.
	Tool     string          `json:"tool,omitempty"`
	ToolKind string          `json:"tool_kind,omitempty"`
	ToolID   string          `json:"tool_id,omitempty"`
	Input    json.RawMessage `json:"input,omitempty"`
	IsError  bool            `json:"is_error,omitempty"`
	// Parent is the call that launched the subagent the event is of, by its ToolID; empty in those of the agent itself.
	// Subagent is the one a call launches, when it does.
	Parent   string    `json:"parent,omitempty"`
	Subagent *Subagent `json:"subagent,omitempty"`
	// Background says, in a call's result, that the subagent it launched goes on until its SubagentEnd.
	Background bool `json:"background,omitempty"`
	// Permission is what the agent asks to do, and Decision how the user answered it, by its id in Request.
	Permission *agent.PermissionAsked `json:"permission,omitempty"`
	Request    string                 `json:"request,omitempty"`
	Decision   string                 `json:"decision,omitempty"`
	// Answers are the user's answers to the questions of a call to AskTool, by question.
	Answers map[string]string `json:"answers,omitempty"`
	// CostUSD is what the conversation cost up to the end of the turn, and Tokens what the turn used.
	CostUSD float64       `json:"cost_usd,omitempty"`
	Tokens  *agent.Tokens `json:"tokens,omitempty"`
	// Stop is why a turn ended, and Subtype how Claude Code says it, such as success or error_during_execution.
	Stop    string `json:"stop,omitempty"`
	Subtype string `json:"subtype,omitempty"`
	// Worktree is what the worktree of a conversation holds, in the notice that it stays.
	Worktree *Left `json:"worktree,omitempty"`
	// Changes are the files the turn changed, kept without their diffs, which the API gives by the event's Seq.
	Changes *Changes `json:"changes,omitempty"`
	// Git is what a git event is about.
	Git *GitDone `json:"git,omitempty"`
	// Code names a notice, or what a git event says; State is a conversation's new state.
	Code  string `json:"code,omitempty"`
	State string `json:"state,omitempty"`
}

// Subagent is an agent the agent launches with a call to a tool, to do a part of the work: its Type, such as Explore,
// and what it is for, in a few words.
type Subagent struct {
	Type  string `json:"type,omitempty"`
	Title string `json:"title,omitempty"`
}

// Kept says the event is one kamar keeps, not only shows.
func (e Event) Kept() bool { return e.Kind != Delta && e.Kind != State }

// Read is what a line of Claude Code's output says.
type Read struct {
	Events    []Event
	SessionID string
	Model     string
	// Fast is how Claude Code says its fast mode stands, on, off or cooldown, in the lines that say it: empty in the rest,
	// and from a Claude Code without fast mode.
	Fast string
	// Starts says a turn starts: Claude Code says so first in each, also in one it starts by itself, as when a command it
	// left in the background ends.
	Starts bool
	// Title is the one Claude Code gave the conversation, when the line gives it.
	Title string
	// Commands are what the user can call with a slash, in the line that answers agent.CommandsLine.
	Commands []Command
	// Models are those an agent of the Agent Client Protocol offers, in the line of kamar's own that says them.
	Models []AgentModel
	// Answer is what Claude Code says to one of agent.ModelLines, or to agent.SettingsLine.
	Answer *Answer
	// Worktree is what the conversation's worktree holds, in the line Tidy gives, and Tidied says Tidy is over.
	Worktree *Left
	Tidied   bool
	// Config is the folder of the Claude Code configuration the conversation runs with, empty for Claude Code's own, in
	// the line Start gives.
	Config *string
	// Changes are what the turn, and the whole conversation, changed in its worktree, in the line the Host gives.
	Changes *TurnChanges
	// Git is the answer to a GitOrder, in the line GitLine gives.
	Git *GitAnswer
}

// AgentModel is a model an agent of the Agent Client Protocol offers: its id, which a conversation names, and its name.
type AgentModel struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Command is a command or a skill of Claude Code's the user calls with a slash: its name without it, what it does and
// what it takes after its name.
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"argumentHint,omitempty"`
}

// Answer is Claude Code's to a request with this id: the model and the effort it goes on with, for the one that asks for
// them, or why it did not do it.
type Answer struct {
	Request string
	Model   string
	Effort  string
	Refused string
}

// maxOutput is the most of a tool's output kamar keeps.
const maxOutput = 64 << 10

// ReadLine reads a line of Claude Code's output on its own, without the lines before it.
func ReadLine(line []byte) Read { return new(Reader).Line(line) }

// Reader reads the lines of one Claude Code's output in order, remembering what a line needs of those before it: a
// skill's instructions come as a message of Claude Code's right after the result of the call to Skill that loaded it.
type Reader struct {
	// skills are the calls to Skill whose result has not come; loaded is, by the Parent of who called it, the one whose
	// result was the latest message there.
	skills map[string]bool
	loaded map[string]string
	// parents are the calls to tools of subagents whose result has not come, each with its Parent.
	parents map[string]string
	// background are the calls that launched a subagent that goes on without them and has not ended, each with its Parent.
	background map[string]string
	// stopped says Claude Code said the user interrupted the turn, whose result then comes as an error.
	stopped bool
}

// NewReader reads on the output of a Claude Code whose earlier lines another Reader read, which left background, the
// calls of the subagents still in the background, each with its Parent.
func NewReader(background map[string]string) *Reader {
	return &Reader{background: background}
}

// Background says whether a subagent goes on in the background.
func (rd *Reader) Background() bool { return len(rd.background) > 0 }

// Line reads the next line of Claude Code's output.
func (rd *Reader) Line(line []byte) Read {
	var r Read
	var head struct {
		Type      string `json:"type"`
		Subtype   string `json:"subtype"`
		SessionID string `json:"session_id"`
		Model     string `json:"model"`
		Fast      string `json:"fast_mode_state"`
		Title     string `json:"title"`
		// Synthetic and Meta mark a message Claude Code adds as the user's, not one the user wrote.
		Synthetic bool `json:"isSynthetic"`
		Meta      bool `json:"isMeta"`
		// Worktree comes in the line of kamar's own that says what the conversation's worktree holds.
		Worktree json.RawMessage `json:"worktree"`
		// Config comes in the one that says the configuration it runs with.
		Config string `json:"claude_config"`
		// Parent is the call to Agent whose subagent wrote the line.
		Parent string `json:"parent_tool_use_id"`
		// These come in what Claude Code says of a task it runs apart, by the call that started it.
		ToolUseID    string `json:"tool_use_id"`
		TaskType     string `json:"task_type"`
		Backgrounded bool   `json:"is_backgrounded"`
		Status       string `json:"status"`
		Summary      string `json:"summary"`
	}
	if json.Unmarshal(line, &head) != nil {
		return r
	}
	parent := head.Parent
	loaded := rd.loaded[parent]
	if head.Type == "assistant" || head.Type == "user" || head.Type == "result" {
		delete(rd.loaded, parent)
	}
	now := time.Now().UTC()
	add := func(e Event) {
		e.At = now
		if e.Parent == "" {
			e.Parent = parent
		}
		r.Events = append(r.Events, e)
	}
	switch head.Type {
	case modelsLine:
		var m struct {
			Models []AgentModel `json:"models"`
		}
		_ = json.Unmarshal(line, &m)
		r.Models = m.Models
	case eventLine:
		var e struct {
			Event Event `json:"event"`
		}
		if json.Unmarshal(line, &e) == nil && e.Event.Kind != "" {
			r.Events = append(r.Events, e.Event)
		}
	case worktreeLine:
		_ = json.Unmarshal(head.Worktree, &r.Worktree)
	case tidiedLine:
		r.Tidied = true
	case accountLine:
		r.Config = &head.Config
	case changesLine:
		_ = json.Unmarshal(line, &r.Changes)
	case gitLine:
		var g struct {
			Git *GitAnswer `json:"git"`
		}
		_ = json.Unmarshal(line, &g)
		r.Git = g.Git
	case "system":
		if head.Subtype == "init" {
			r.Starts, r.SessionID, r.Model, r.Fast = true, head.SessionID, head.Model, head.Fast
		}
		switch {
		case head.Subtype == "task_started" && head.TaskType == "local_agent" && head.Backgrounded:
			rd.leaves(head.ToolUseID, rd.parents[head.ToolUseID])
		case head.Subtype == "task_notification":
			if by, ok := rd.background[head.ToolUseID]; ok {
				delete(rd.background, head.ToolUseID)
				add(Event{Kind: SubagentEnd, ToolID: head.ToolUseID, Parent: by, Text: clip(head.Summary, maxOutput), IsError: head.Status != "completed"})
			}
		}
		if strings.Contains(head.Subtype, "title") && strings.TrimSpace(head.Title) != "" {
			r.Title = strings.TrimSpace(head.Title)
		}
	case "stream_event":
		var e struct {
			Event struct {
				Type  string `json:"type"`
				Delta struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Thinking string `json:"thinking"`
				} `json:"delta"`
			} `json:"event"`
		}
		// What a subagent writes comes whole: its fragments would mix with those of the agent, which wait for its result.
		if json.Unmarshal(line, &e) != nil || e.Event.Type != "content_block_delta" || parent != "" {
			break
		}
		switch d := e.Event.Delta; d.Type {
		case "text_delta":
			add(Event{Kind: Delta, Block: Text, Text: d.Text})
		case "thinking_delta":
			add(Event{Kind: Delta, Block: Thinking, Text: d.Thinking})
		}
	case "assistant", "user":
		var e struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			// LocalCommand is the command of Claude Code's own this is the output of.
			LocalCommand struct {
				Command string `json:"command"`
			} `json:"local_command_run"`
		}
		if json.Unmarshal(line, &e) != nil {
			break
		}
		if e.LocalCommand.Command == "model" {
			// The model changed, as kamar asked: the conversation says which one it has.
			break
		}
		var blocks []struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Thinking  string          `json:"thinking"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
			Content   json.RawMessage `json:"content"`
			IsError   bool            `json:"is_error"`
		}
		if json.Unmarshal(e.Message.Content, &blocks) != nil {
			var text string
			if json.Unmarshal(e.Message.Content, &text) == nil && strings.TrimSpace(text) != "" && head.Type == "user" {
				if head.Synthetic || head.Meta || parent != "" {
					added(loaded, text, add)
				} else {
					add(Event{Kind: Notice, Text: localOutput(text)})
				}
			}
			break
		}
		for _, b := range blocks {
			switch {
			case b.Type == "text" && strings.TrimSpace(b.Text) != "" && head.Type == "assistant":
				add(Event{Kind: Text, Text: b.Text})
			case b.Type == "text" && strings.TrimSpace(b.Text) != "" && (head.Synthetic || head.Meta || parent != ""):
				// What is said to a subagent is what its call asks it, or the instructions of a skill it loaded.
				added(loaded, b.Text, add)
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				if strings.HasPrefix(b.Text, "[Request interrupted") {
					rd.stopped = true
					add(Event{Kind: Notice, Code: NoticeInterrupted})
				} else {
					add(Event{Kind: Notice, Text: b.Text})
				}
			case b.Type == "thinking" && strings.TrimSpace(b.Thinking) != "":
				add(Event{Kind: Thinking, Text: b.Thinking})
			case b.Type == "tool_use":
				if b.Name == SkillTool {
					if rd.skills == nil {
						rd.skills = map[string]bool{}
					}
					rd.skills[b.ID] = true
				}
				if parent != "" {
					if rd.parents == nil {
						rd.parents = map[string]string{}
					}
					rd.parents[b.ID] = parent
				}
				sub, apart := launches(b.Name, b.Input)
				if apart {
					rd.leaves(b.ID, parent)
				}
				add(Event{Kind: ToolUse, Tool: b.Name, ToolKind: toolKind(b.Name), ToolID: b.ID, Input: b.Input, Subagent: sub})
			case b.Type == "tool_result":
				delete(rd.parents, b.ToolUseID)
				if rd.skills[b.ToolUseID] {
					delete(rd.skills, b.ToolUseID)
					if !b.IsError {
						if rd.loaded == nil {
							rd.loaded = map[string]string{}
						}
						rd.loaded[parent] = b.ToolUseID
					}
				}
				if b.IsError {
					delete(rd.background, b.ToolUseID)
				}
				_, goesOn := rd.background[b.ToolUseID]
				add(Event{Kind: ToolResult, ToolID: b.ToolUseID, Text: clip(output(b.Content), maxOutput), IsError: b.IsError, Background: goesOn})
			}
		}
	case "control_response":
		var e struct {
			Response struct {
				Subtype   string `json:"subtype"`
				RequestID string `json:"request_id"`
				Error     string `json:"error"`
				Response  struct {
					Commands []Command `json:"commands"`
					Applied  *struct {
						Model  string `json:"model"`
						Effort string `json:"effort"`
					} `json:"applied"`
				} `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(line, &e) != nil {
			break
		}
		r.Commands = e.Response.Response.Commands
		for i, c := range r.Commands {
			r.Commands[i].Description = clip(c.Description, 300)
		}
		r.Answer = &Answer{Request: e.Response.RequestID}
		if applied := e.Response.Response.Applied; applied != nil {
			r.Answer.Model, r.Answer.Effort = applied.Model, applied.Effort
		}
		if e.Response.Subtype == "error" {
			if r.Answer.Refused = clip(e.Response.Error, 400); r.Answer.Refused == "" {
				r.Answer.Refused = "error"
			}
		}
	case "control_request":
		if p, ok := agent.AskedPermission(line); ok {
			add(Event{Kind: Permission, Request: p.ID, Tool: p.Tool, ToolKind: toolKind(p.Tool), ToolID: p.ToolUseID, Parent: rd.parents[p.ToolUseID], Permission: &p})
		}
	case "result":
		r.Fast = head.Fast
		var e struct {
			Subtype    string `json:"subtype"`
			IsError    bool   `json:"is_error"`
			Result     string `json:"result"`
			StopReason string `json:"stop_reason"`
			// Terminal says why Claude Code left the turn, such as completed or aborted_streaming.
			Terminal     string  `json:"terminal_reason"`
			TotalCostUSD float64 `json:"total_cost_usd"`
			Usage        struct {
				Input      int64 `json:"input_tokens"`
				Output     int64 `json:"output_tokens"`
				CacheWrite int64 `json:"cache_creation_input_tokens"`
				CacheRead  int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(line, &e) != nil {
			break
		}
		tokens := agent.Tokens{Input: e.Usage.Input, Output: e.Usage.Output, CacheWrite: e.Usage.CacheWrite, CacheRead: e.Usage.CacheRead}
		add(Event{Kind: Cost, CostUSD: e.TotalCostUSD, Tokens: &tokens})
		end := Event{Kind: TurnEnd, Stop: stopOf(e.Subtype, e.StopReason, e.IsError, rd.stopped || strings.HasPrefix(e.Terminal, "aborted")), Subtype: e.Subtype, IsError: e.IsError}
		rd.stopped = false
		if e.IsError {
			end.Text = clip(e.Result, 4000)
		}
		add(end)
	}
	return r
}

// stopOf is why a turn ended, from the subtype, the stop reason and the error of Claude Code's result, and whether the
// user interrupted it.
func stopOf(subtype, reason string, isError, stopped bool) string {
	switch {
	case stopped:
		return StopCancelled
	case subtype == "error_max_turns":
		return StopMaxRequests
	case isError || (subtype != "" && subtype != "success"):
		return StopFailed
	case reason == StopMaxTokens || reason == StopRefusal:
		return reason
	}
	return StopEndTurn
}

// toolKinds are what Claude Code's own tools do; those of MCP servers and the rest are ToolOther.
var toolKinds = map[string]string{
	"Read": ToolReads, "NotebookRead": ToolReads,
	"Edit": ToolEdits, "MultiEdit": ToolEdits, "Write": ToolEdits, "NotebookEdit": ToolEdits,
	"Glob": ToolSearches, "Grep": ToolSearches, "LS": ToolSearches, "ToolSearch": ToolSearches,
	"Bash": ToolExecutes, "BashOutput": ToolExecutes, "KillShell": ToolExecutes, "Monitor": ToolExecutes,
	"WebFetch": ToolFetches, "WebSearch": ToolFetches,
	"Agent": ToolThinks, "Task": ToolThinks, "TodoWrite": ToolThinks,
	"EnterPlanMode": ToolModes, "ExitPlanMode": ToolModes,
}

func toolKind(name string) string {
	if k, ok := toolKinds[name]; ok {
		return k
	}
	return ToolOther
}

// leaves keeps that the subagent launched by the call id, of parent, goes on without it.
func (rd *Reader) leaves(id, parent string) {
	if rd.background == nil {
		rd.background = map[string]string{}
	}
	rd.background[id] = parent
}

// launches is the subagent a call to a tool launches, if it does, and whether it goes on without the call: Claude
// Code's Agent launches one, which was called Task before.
func launches(tool string, input json.RawMessage) (sub *Subagent, apart bool) {
	if tool != "Agent" && tool != "Task" {
		return nil, false
	}
	var in struct {
		Type        string `json:"subagent_type"`
		Description string `json:"description"`
		Background  bool   `json:"run_in_background"`
	}
	_ = json.Unmarshal(input, &in)
	return &Subagent{Type: in.Type, Title: in.Description}, in.Background
}

// SkillTool is Claude Code's tool that loads a skill.
const SkillTool = "Skill"

// added takes what Claude Code adds to the conversation as the user's: right after the result of the call to Skill
// loaded, it is the skill's instructions, which go with the call as its detail; the rest, such as the context of hooks
// and its reminders, is not shown.
func added(loaded, text string, add func(Event)) {
	if loaded != "" {
		add(Event{Kind: ToolDetail, ToolID: loaded, Text: clip(text, maxOutput)})
	}
}

// localOutput is the output of one of Claude Code's own commands without the tag it comes in, and any other text as it is.
func localOutput(text string) string {
	const open, end = "<local-command-stdout>", "</local-command-stdout>"
	if in := strings.TrimSpace(text); strings.HasPrefix(in, open) && strings.HasSuffix(in, end) {
		return strings.TrimSpace(in[len(open) : len(in)-len(end)])
	}
	return text
}

// output is a tool result's content as text: it comes as a string or as blocks of text and images.
func output(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			parts = append(parts, "[image]")
		}
	}
	return strings.Join(parts, "\n")
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}
