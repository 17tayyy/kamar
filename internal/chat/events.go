package chat

import (
	"encoding/json"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/attach"
	"github.com/17tayyy/kamar/internal/sessionlog"
)

// The kinds of events of a conversation: those of the session of its agent, and kamar's own. Delta and State are shown
// live and never kept.
const (
	User             = sessionlog.User
	Text             = sessionlog.Text
	Thinking         = sessionlog.Thinking
	ToolUse          = sessionlog.ToolUse
	ToolResult       = sessionlog.ToolResult
	ToolDetail       = sessionlog.ToolDetail
	SubagentEnd      = sessionlog.SubagentEnd
	Permission       = sessionlog.Permission
	PermissionAnswer = "permission_answer"
	Cost             = sessionlog.Cost
	TurnEnd          = sessionlog.TurnEnd
	Notice           = sessionlog.Notice
	// FilesChanged says which files the turn changed in the conversation's worktree, just before the turn ends.
	FilesChanged = "files_changed"
	// Git says what kamar did with the conversation's worktree or its pull request, as the user asked, by code.
	Git   = "git"
	Delta = sessionlog.Delta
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
	NoticeInterrupted = sessionlog.NoticeInterrupted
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

// Why a turn ended, as a turn_end's Stop says it.
const (
	StopEndTurn     = sessionlog.StopEndTurn
	StopMaxTokens   = sessionlog.StopMaxTokens
	StopMaxRequests = sessionlog.StopMaxRequests
	StopRefusal     = sessionlog.StopRefusal
	StopCancelled   = sessionlog.StopCancelled
	StopFailed      = sessionlog.StopFailed
)

// What a tool does, whatever the provider calls it.
const (
	ToolReads    = sessionlog.ToolReads
	ToolEdits    = sessionlog.ToolEdits
	ToolSearches = sessionlog.ToolSearches
	ToolExecutes = sessionlog.ToolExecutes
	ToolFetches  = sessionlog.ToolFetches
	ToolThinks   = sessionlog.ToolThinks
	ToolModes    = sessionlog.ToolModes
	ToolOther    = sessionlog.ToolOther
)

// SkillTool is Claude Code's tool that loads a skill.
const SkillTool = sessionlog.SkillTool

// Subagent is an agent the agent launches with a call to a tool.
type Subagent = sessionlog.Subagent

// Event is something that happened in a conversation, as kamar keeps and shows it.
type Event struct {
	Seq  int64     `json:"seq,omitempty"`
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	Text string    `json:"text,omitempty"`
	// Files are the files the user attached to what they said.
	Files []attach.File `json:"files,omitempty"`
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

// Kept says the event is one kamar keeps, not only shows.
func (e Event) Kept() bool { return e.Kind != Delta && e.Kind != State }

// ofSession is an event of the agent's session as one of the conversation.
func ofSession(e sessionlog.Event) Event {
	return Event{Kind: e.Kind, At: e.At, Text: e.Text, Block: e.Block, Tool: e.Tool, ToolKind: e.ToolKind, ToolID: e.ToolID, Input: e.Input,
		IsError: e.IsError, Parent: e.Parent, Subagent: e.Subagent, Background: e.Background, Permission: e.Permission, Request: e.Request,
		CostUSD: e.CostUSD, Tokens: e.Tokens, Stop: e.Stop, Subtype: e.Subtype, Code: e.Code}
}

// Read is what a line of Claude Code's output, or one of kamar's own among them, says to a conversation.
type Read struct {
	sessionlog.Read
	// Events are those of the conversation, over the session's own of the Read above.
	Events []Event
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
const maxOutput = sessionlog.MaxOutput

// ReadLine reads a line of Claude Code's output on its own, without the lines before it.
func ReadLine(line []byte) Read { return new(Reader).Line(line) }

// Reader reads the lines of one conversation in order: those of its Claude Code, and kamar's own among them.
type Reader struct{ agent sessionlog.Reader }

// NewReader reads on the output of a Claude Code whose earlier lines another Reader read, which left background, the
// calls of the subagents still in the background, each with its Parent.
func NewReader(background map[string]string) *Reader {
	return &Reader{agent: *sessionlog.NewReader(background)}
}

// Background says whether a subagent goes on in the background.
func (rd *Reader) Background() bool { return rd.agent.Background() }

// Line reads the next line of the conversation.
func (rd *Reader) Line(line []byte) Read {
	r := Read{Read: rd.agent.Line(line)}
	for _, e := range r.Read.Events {
		r.Events = append(r.Events, ofSession(e))
	}
	var head struct {
		Type string `json:"type"`
		// Worktree comes in the line of kamar's own that says what the conversation's worktree holds.
		Worktree json.RawMessage `json:"worktree"`
		// Config comes in the one that says the configuration it runs with.
		Config string `json:"claude_config"`
	}
	if json.Unmarshal(line, &head) != nil {
		return r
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
			r.Commands[i].Description = sessionlog.Clip(c.Description, 300)
		}
		r.Answer = &Answer{Request: e.Response.RequestID}
		if applied := e.Response.Response.Applied; applied != nil {
			r.Answer.Model, r.Answer.Effort = applied.Model, applied.Effort
		}
		if e.Response.Subtype == "error" {
			if r.Answer.Refused = sessionlog.Clip(e.Response.Error, 400); r.Answer.Refused == "" {
				r.Answer.Refused = "error"
			}
		}
	}
	return r
}
