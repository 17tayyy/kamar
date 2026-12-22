package config

import "time"

// TaskSettings are what kamar.yaml says of how the tasks of a repository run, with its defaults filled in: kamar runs
// its own tasks by them, and hands them with each task to the computer that runs it. To add one, add its field here, fill
// it in Config.TaskSettings, and have the runs of both go by it: in queue.TaskOf when the factory takes it with each task,
// in Factory.Configure when it holds for every task, or in Exec.Configure when it is neither's.
type TaskSettings struct {
	// Author is who the commits are by, when the repository's project says.
	Author string `json:"author,omitempty"`
	// Language is the one kamar writes in for the user, which the agents write their summaries in.
	Language string `json:"language,omitempty"`
	// Learn says whether the task's agent says at the end what it learned, LearnNotes the most notes it proposes from
	// it, and ReviewNotes whether a reviewer judges them.
	Learn       bool `json:"learn,omitempty"`
	LearnNotes  int  `json:"learn_notes,omitempty"`
	ReviewNotes bool `json:"review_notes,omitempty"`
	// Agents are the model and effort each agent of the task runs with; nil from a server of before, whose tasks run
	// with kamar's defaults.
	Agents *Agents `json:"agents,omitempty"`
	// Rounds is the most rounds of the task before it needs a person; 0 from a server of before, whose tasks take
	// kamar's default. The --rounds of the kamar that runs it goes over it.
	Rounds int `json:"rounds,omitempty"`
	// Setup is the repository's setup command, which readies the task's new worktree, and Verify how to try a change end
	// to end in it.
	Setup  string `json:"setup,omitempty"`
	Verify string `json:"verify,omitempty"`
	// MCP are the repository's MCP servers, which the task's agent may use, with the repository's secrets they name.
	MCP []MCPServer `json:"mcp_servers,omitempty"`
	// NoFixes keeps "Fixes <issue>" out of the task's pull request, as its repository says.
	NoFixes bool `json:"no_fixes,omitempty"`
	// Public says the repository is marked public, so that what kamar writes in it is for anyone to read whatever GitHub
	// says.
	Public bool `json:"public,omitempty"`
	// LiveEvery is how often what the task's worktree changes while it runs is kept, when that changed, and LiveLimit the
	// most bytes of diffs that carries; it is not when LiveEvery is 0.
	LiveEvery time.Duration `json:"live_every,omitempty"`
	LiveLimit int           `json:"live_limit,omitempty"`
}

// TaskSettings are how the tasks of the repository at source run; for one kamar.yaml does not have, as for none, only
// what holds for every task.
func (c Config) TaskSettings(source string) TaskSettings {
	agents := c.AgentRuns()
	s := TaskSettings{Author: c.ProjectNamed(c.ProjectOf(source)).Author, Language: c.Strange.Language,
		Learn: c.Learns(), LearnNotes: c.LearnsNotes(), ReviewNotes: c.Learns() && c.ReviewsNotes(),
		Agents: &agents, Rounds: c.ReviewRounds(), LiveEvery: c.Live.Interval(), LiveLimit: c.Live.Limit()}
	for _, rp := range c.Repos {
		if rp.Source == source {
			s.Setup, s.Verify, s.MCP, s.NoFixes, s.Public = rp.Setup, rp.Verify, rp.MCP, !rp.LinksFixes(), rp.Public
			break
		}
	}
	return s
}
