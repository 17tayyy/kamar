package config

import (
	"fmt"
	"slices"
	"strings"
)

// The agents kamar runs Claude Code as, by their key in kamar.yaml's agents block.
const (
	// AgentPlan is the planner, which makes the task of an issue before its first round.
	AgentPlan = "plan"
	// AgentTask is the agent of a task, which implements it in its rounds.
	AgentTask = "task"
	// AgentTrial is the agent of a task trying its change end to end.
	AgentTrial = "trial"
	// AgentReviewer is the reviewer of a task's change.
	AgentReviewer = "reviewer"
	// AgentLearn is the agent of a task saying at the end what it learned and, on a public repository, what its pull
	// request says.
	AgentLearn = "learn"
	// AgentNotes is the reviewer of the notes a task learned.
	AgentNotes = "notes"
	// AgentLibrarian is each of the librarian's agents.
	AgentLibrarian = "librarian"
	// AgentFixNotes is the agent that fixes a note of the brain a check found wrong.
	AgentFixNotes = "fix_notes"
	// AgentBriefs is the agent that writes the brief of a pull request.
	AgentBriefs = "briefs"
	// AgentStrange is Strange's own agents: the notes of a release and the reading of a new repository.
	AgentStrange = "strange"
)

// AgentNames are the agents in the order Settings shows them.
var AgentNames = []string{AgentPlan, AgentTask, AgentTrial, AgentReviewer, AgentLearn, AgentNotes, AgentLibrarian, AgentFixNotes, AgentBriefs, AgentStrange}

// DefaultModel is the model every agent runs with unless kamar.yaml says otherwise: what they all ran with before kamar
// chose it.
const DefaultModel = "claude-opus-5-5"

// MaxModel is how long the name of a model may be.
const MaxModel = 80

// The efforts Claude Code takes, from least to most.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// defaultEfforts are the efforts the agents ran with before kamar chose them, which they keep unless kamar.yaml says
// otherwise: Claude Code's medium for Opus, but for the reviewer of notes, which loaded the user's own xhigh, and the
// librarian, which kamar held to low.
var defaultEfforts = map[string]string{AgentNotes: "xhigh", AgentLibrarian: "low"}

// AgentRun is the Claude model and effort one of kamar's agents runs with; empty, the agent's default.
type AgentRun struct {
	Model  string `yaml:"model,omitempty" json:"model"`
	Effort string `yaml:"effort,omitempty" json:"effort"`
}

// Agents are the model and effort of each of kamar's agents, which kamar passes to Claude Code on every run of it,
// also when the run goes on in the session of another.
type Agents struct {
	Plan      AgentRun `yaml:"plan,omitempty" json:"plan"`
	Task      AgentRun `yaml:"task,omitempty" json:"task"`
	Trial     AgentRun `yaml:"trial,omitempty" json:"trial"`
	Reviewer  AgentRun `yaml:"reviewer,omitempty" json:"reviewer"`
	Learn     AgentRun `yaml:"learn,omitempty" json:"learn"`
	Notes     AgentRun `yaml:"notes,omitempty" json:"notes"`
	Librarian AgentRun `yaml:"librarian,omitempty" json:"librarian"`
	FixNotes  AgentRun `yaml:"fix_notes,omitempty" json:"fix_notes"`
	Briefs    AgentRun `yaml:"briefs,omitempty" json:"briefs"`
	Strange   AgentRun `yaml:"strange,omitempty" json:"strange"`
	// Harness is what the agents that work in a task's worktree, the task's, the trial's and the reviewer's, work
	// with besides Claude Code's own default tools.
	Harness Harness `yaml:"harness,omitempty" json:"harness"`
}

// DefaultDenied are the uses of a tool the agents of a task may never make, whatever kamar.yaml adds to them: kamar
// pushes the branch itself, and what an agent did in a worktree it moved to would be on another branch. Its subagents may
// have worktrees of their own, as in a session.
var DefaultDenied = append([]string{"Bash(git push *)", "EnterWorktree"}, Outward...)

// Outward are the tools of Claude Code's, or the uses of one, that take something out of the computer, or leave work for
// when nobody is there: a task reads text that others wrote, and could end up publishing. A subagent with the isolation
// remote is a session in the cloud, as RemoteTrigger's.
var Outward = []string{"PublishPlugin", "SavePlugin", "ShareOnboardingGuide", "RemoteTrigger", "Agent(isolation:remote)",
	"PushNotification", "CronCreate", "ScheduleWakeup"}

// Harness is what the agents of a task work with besides Claude Code's default tools.
type Harness struct {
	// Denied are the uses of a tool they may never make besides DefaultDenied, as Claude Code's permission rules
	// write them, such as "WebFetch".
	Denied []string `yaml:"denied,omitempty" json:"denied"`
	// UserSettings loads the user's own Claude Code settings, their skills and plugins with them; nil, on.
	UserSettings *bool `yaml:"user_settings,omitempty" json:"user_settings"`
	// UserMCP are the user's own MCP servers, by name, that they get besides the repository's: none unless chosen,
	// since a task reads text that others wrote.
	UserMCP []string `yaml:"user_mcp,omitempty" json:"user_mcp"`
}

// MaxHarness is how many rules, or MCP servers of the user's, a harness takes.
const MaxHarness = 100

// Denials are the uses h denies: DefaultDenied, always, and those it adds.
func (h Harness) Denials() []string {
	out := slices.Clone(DefaultDenied)
	for _, d := range h.Denied {
		if d = strings.TrimSpace(d); d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// LoadsUserSettings says the agents load the user's own Claude Code settings.
func (h Harness) LoadsUserSettings() bool { return h.UserSettings == nil || *h.UserSettings }

// at is where the agent of a name keeps its run in a, nil for a name that is no agent's.
func (a *Agents) at(name string) *AgentRun {
	switch name {
	case AgentPlan:
		return &a.Plan
	case AgentTask:
		return &a.Task
	case AgentTrial:
		return &a.Trial
	case AgentReviewer:
		return &a.Reviewer
	case AgentLearn:
		return &a.Learn
	case AgentNotes:
		return &a.Notes
	case AgentLibrarian:
		return &a.Librarian
	case AgentFixNotes:
		return &a.FixNotes
	case AgentBriefs:
		return &a.Briefs
	case AgentStrange:
		return &a.Strange
	}
	return nil
}

// Run is what a says of the agent of a name, as it says it: empty where it leaves the default.
func (a Agents) Run(name string) AgentRun {
	if at := a.at(name); at != nil {
		return *at
	}
	return AgentRun{}
}

// Set has the agent of a name run with r; a name that is no agent's changes nothing.
func (a *Agents) Set(name string, r AgentRun) {
	if at := a.at(name); at != nil {
		*at = r
	}
}

// DefaultAgentRun is what an agent runs with when kamar.yaml says nothing of it.
func DefaultAgentRun(name string) AgentRun {
	effort := defaultEfforts[name]
	if effort == "" {
		effort = "medium"
	}
	return AgentRun{Model: DefaultModel, Effort: effort}
}

// Of is the model and effort the agent of a name runs with, its defaults filling what a leaves empty.
func (a Agents) Of(name string) AgentRun {
	def := DefaultAgentRun(name)
	r := def
	if at := a.at(name); at != nil {
		r = *at
	}
	if r.Model == "" {
		r.Model = def.Model
	}
	if r.Effort == "" {
		r.Effort = def.Effort
	}
	return r
}

// Check says what of a Claude Code cannot run with: a model with spaces or too long, or an effort it does not take.
func (a Agents) Check() error {
	for _, name := range AgentNames {
		r := *a.at(name)
		if m := r.Model; len(m) > MaxModel || strings.ContainsFunc(m, func(c rune) bool { return c <= ' ' || c == 0x7f }) {
			return fmt.Errorf("agents: %s: model %q: say one such as opus, sonnet or %s", name, m, DefaultModel)
		}
		if r.Effort != "" && !slices.Contains(Efforts, r.Effort) {
			return fmt.Errorf("agents: %s: effort %q: say %s", name, r.Effort, strings.Join(Efforts, ", "))
		}
	}
	for key, list := range map[string][]string{"denied": a.Harness.Denied, "user_mcp": a.Harness.UserMCP} {
		if len(list) > MaxHarness {
			return fmt.Errorf("agents: harness: %s takes up to %d", key, MaxHarness)
		}
	}
	for _, d := range a.Harness.Denied {
		if strings.TrimSpace(d) == "" || strings.Contains(d, ",") {
			return fmt.Errorf("agents: harness: denied %q: say one rule, such as Bash(git push *)", d)
		}
	}
	for _, m := range a.Harness.UserMCP {
		if strings.TrimSpace(m) == "" || strings.ContainsFunc(m, func(c rune) bool { return c <= ' ' || c == ',' }) {
			return fmt.Errorf("agents: harness: user_mcp %q: say the name of one of your MCP servers", m)
		}
	}
	return nil
}

// agentDefaults are what each agent runs with when the agents block says nothing of it: kamar's defaults, but the
// librarian and the agent that fixes notes take strange.model, which chose their model before the block, when set.
func (c Config) agentDefaults() Agents {
	var a Agents
	for _, name := range AgentNames {
		*a.at(name) = DefaultAgentRun(name)
	}
	if m := strings.TrimSpace(c.Strange.Model); m != "" {
		a.Librarian.Model, a.FixNotes.Model = m, m
	}
	return a
}

// AgentRuns are the model and effort of every agent as kamar runs them, defaults filled in, and their harness.
func (c Config) AgentRuns() Agents {
	out := c.agentDefaults()
	loads := c.Agents.Harness.LoadsUserSettings()
	out.Harness = Harness{UserSettings: &loads,
		Denied:  append([]string{}, c.Agents.Harness.Denied...),
		UserMCP: append([]string{}, c.Agents.Harness.UserMCP...)}
	for _, name := range AgentNames {
		r, at := c.Agents.Run(name), out.at(name)
		if r.Model != "" {
			at.Model = r.Model
		}
		if r.Effort != "" {
			at.Effort = r.Effort
		}
	}
	return out
}

// TrimAgents is a as kamar.yaml keeps it: without what each agent would run with anyway.
func (c Config) TrimAgents(a Agents) Agents {
	def := c.agentDefaults()
	out := Agents{Harness: a.Harness}
	out.Harness.Denied = slices.DeleteFunc(slices.Clone(out.Harness.Denied), func(d string) bool { return slices.Contains(DefaultDenied, d) })
	if len(out.Harness.Denied) == 0 {
		out.Harness.Denied = nil
	}
	if len(out.Harness.UserMCP) == 0 {
		out.Harness.UserMCP = nil
	}
	if out.Harness.LoadsUserSettings() {
		out.Harness.UserSettings = nil
	}
	for _, name := range AgentNames {
		r, d, at := a.Run(name), def.Run(name), out.at(name)
		if r.Model != "" && r.Model != d.Model {
			at.Model = r.Model
		}
		if r.Effort != "" && r.Effort != d.Effort {
			at.Effort = r.Effort
		}
	}
	return out
}
