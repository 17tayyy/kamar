// Package factory takes tasks through their steps, each a bounded agent run judged by checks the agent does not run.
package factory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

// Task is one piece of work on a repository: its id, where the repository is, what to do, and the checks that judge
// it. OnEvent, when set, gets the events of its agent instead of the runner's OnEvent.
type Task struct {
	ID      string
	Source  string
	Base    string
	Text    string
	Gates   []gates.Gate
	OnEvent func(agent.Event)
}

// Limits bound one step: turns and time for the agent, and time for each gate.
type Limits struct {
	MaxTurns int
	Agent    time.Duration
	Gate     time.Duration
}

// Factory runs tasks with its data under Data: the clones in repos/, the worktrees in worktrees/ and every run's
// events in runs/. Identity is who the commits of its agents and its own are by; empty, git's own setting.
type Factory struct {
	Data     string
	Runner   agent.Runner
	Model    string
	Effort   string
	Limits   Limits
	Identity repo.Identity
}

// agentSettings are the Claude Code settings every agent runs with: no auto memory, since what an agent learns goes
// through kamar, and no attribution in commits and pull requests.
const agentSettings = `{"autoMemoryEnabled":false,"attribution":{"commit":"","pr":"","sessionUrl":false}}`

// Report is what came of a task.
type Report struct {
	ID          string
	Worktree    repo.Worktree
	Log         string
	Agent       agent.Result
	CommittedBy bool
	Commits     []string
	DiffStat    string
	Gates       []gates.Outcome
}

// Done reports whether the agent finished, left commits, and every gate passed.
func (r Report) Done() bool {
	return !r.Agent.IsError && len(r.Commits) > 0 && gates.Passed(r.Gates)
}

var implementTools = []string{"Read", "Edit", "Write", "Bash"}

// Implement runs a task in one step: an agent makes the change in a worktree of kamar's clone, kamar commits what it
// left uncommitted, and the gates judge the branch. A run that stops short, by its limits or ctx, returns the report
// so far and the error.
func (f Factory) Implement(ctx context.Context, t Task) (Report, error) {
	r := Report{ID: t.ID}
	if r.ID == "" {
		r.ID = newID()
	}
	var err error
	if r.Worktree, err = f.worktree(ctx, t, r.ID); err != nil {
		return r, err
	}
	r.Log = filepath.Join(f.Data, "runs", r.ID, "implement.jsonl")
	if err := os.MkdirAll(filepath.Dir(r.Log), 0o700); err != nil {
		return r, err
	}
	log, err := os.Create(r.Log)
	if err != nil {
		return r, err
	}
	defer log.Close()
	prompt, err := implementPrompt(r.Worktree, t.Text)
	if err != nil {
		return r, err
	}
	actx, cancel := context.WithTimeout(ctx, f.limit(f.Limits.Agent, 30*time.Minute))
	defer cancel()
	runner := f.Runner
	if t.OnEvent != nil {
		runner.OnEvent = t.OnEvent
	}
	r.Agent, err = runner.Run(actx, agent.Spec{
		Dir: r.Worktree.Dir, Prompt: prompt, Tools: implementTools, Allowed: implementTools,
		Denied: []string{"Bash(git push *)"}, Model: f.Model, Effort: f.Effort, MaxTurns: f.maxTurns(), Log: log,
		Settings: agentSettings, Env: f.Identity.Env(),
	})
	if err != nil {
		return r, fmt.Errorf("the agent did not finish: %w", err)
	}
	dirty, err := r.Worktree.Dirty(ctx)
	if err != nil {
		return r, err
	}
	if dirty {
		if err := r.Worktree.CommitAll(ctx, f.Identity, "Uncommitted work of the agent\n\nTask: "+firstLine(t.Text)); err != nil {
			return r, err
		}
		r.CommittedBy = true
	}
	if r.Commits, err = r.Worktree.Commits(ctx); err != nil {
		return r, err
	}
	if r.DiffStat, err = r.Worktree.DiffStat(ctx); err != nil {
		return r, err
	}
	r.Gates = gates.Run(ctx, r.Worktree.Dir, t.Gates, f.limit(f.Limits.Gate, 15*time.Minute))
	return r, ctx.Err()
}

// clones serialises the work on each clone: fetching and adding worktrees, which git does not allow at once.
var clones sync.Map

// worktree brings the task's clone up to date and makes the task's worktree in it, one task of a clone at a time.
func (f Factory) worktree(ctx context.Context, t Task, id string) (repo.Worktree, error) {
	dir := filepath.Join(f.Data, "repos", repo.Name(t.Source))
	mu, _ := clones.LoadOrStore(dir, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	clone, err := repo.Sync(ctx, t.Source, dir)
	if err != nil {
		return repo.Worktree{}, err
	}
	base := t.Base
	if base == "" {
		if base, err = clone.DefaultBranch(ctx); err != nil {
			return repo.Worktree{}, err
		}
	}
	return clone.AddWorktree(ctx, filepath.Join(f.Data, "worktrees", id), "kamar/"+id, base)
}

func (f Factory) limit(d, otherwise time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return otherwise
}

func (f Factory) maxTurns() int {
	if f.Limits.MaxTurns > 0 {
		return f.Limits.MaxTurns
	}
	return 60
}

var implementTemplate = template.Must(template.New("implement").Parse(`You are working on a task in a git worktree of this repository, on the branch {{.Branch}}, made from {{.Base}}.

Task:
{{.Task}}

How to work:
- Work only inside this directory.
- Make the change the task asks for, following the repository's own conventions, and its CLAUDE.md if it has one.
- Run the project's checks that apply, and fix what your change breaks.
- Do not change tests to make them pass, unless the task is about those tests.
- Commit your work with git when it is done, with a message that says what changed and why. Do not push: kamar pushes the branch and opens the pull request.
- Nobody will answer questions while you work. If something is unclear, make the most reasonable choice and say so at the end. If the task cannot be done, stop and say why.

When you finish, reply with a short summary: what you changed, what you checked, and anything left open or decided on your own.
`))

func implementPrompt(w repo.Worktree, task string) (string, error) {
	var b strings.Builder
	err := implementTemplate.Execute(&b, struct{ Branch, Base, Task string }{w.Branch, w.Base, strings.TrimSpace(task)})
	return b.String(), err
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func newID() string {
	raw := make([]byte, 4)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}
