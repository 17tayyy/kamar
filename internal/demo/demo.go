// Package demo runs one task through kamar's whole pipeline, as kamar demo does, without network and without the
// user's plan: a planner, rounds of an agent and the gates, a reviewer, a trial and a pull request, on an example
// repository of its own. Every agent is a claude that answers from a script, and the pull request is a file.
package demo

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

//go:embed claude.sh
var claude []byte

// Issue is what the demo hands to kamar, as a person would an issue.
const Issue = `greet.sh should greet people by name

Right now sh greet.sh says Hello, world! whoever runs it. Given a name, as in sh greet.sh Ada, it should greet that
name instead, and keep greeting the world when it gets none.`

// Verify is how the demo's repository says a change is tried end to end.
const Verify = "Run sh greet.sh with a name and without one, and read what it prints."

// Result is how the demo went: its task's report, its pull request and where it left everything.
type Result struct {
	Report factory.Report
	PR     github.Opened
	// Repo is the example repository, which got the task's branch, and PRFile the pull request.
	Repo, PRFile string
}

// Run runs the demo in dir, which it makes and which must be empty or missing, and has onEvent hear what each agent
// does as it does it.
func Run(ctx context.Context, dir string, onEvent func(agent.Event)) (Result, error) {
	var res Result
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return res, fmt.Errorf("%s is not empty: the demo needs a folder of its own", dir)
	}
	bin := filepath.Join(dir, "bin", "claude")
	res.Repo = filepath.Join(dir, "example")
	if err := os.MkdirAll(filepath.Dir(bin), 0o700); err != nil {
		return res, err
	}
	if err := os.WriteFile(bin, claude, 0o755); err != nil {
		return res, err
	}
	if err := exampleRepo(ctx, res.Repo); err != nil {
		return res, fmt.Errorf("making the example repository: %w", err)
	}
	f := factory.Factory{
		Data:     filepath.Join(dir, "data"),
		Runner:   agent.Runner{Binary: bin, OnEvent: onEvent},
		Limits:   factory.Limits{Rounds: 2, Agent: 2 * time.Minute, Gate: time.Minute},
		Identity: repo.Identity{Name: "kamar demo", Email: "demo@example.com"},
		Review:   true,
	}
	t := factory.Task{Source: res.Repo, Text: Issue, Plan: true, Verify: Verify,
		Gates: []gates.Gate{{Name: "test", Command: "sh test.sh"}}}
	r, err := f.Run(ctx, t)
	res.Report = r
	if err != nil {
		return res, err
	}
	if !r.Done() {
		return res, fmt.Errorf("the task did not end done: %s", r.Why)
	}
	if r.Plan != nil {
		t.Text = r.Plan.Text
	}
	p := &local{origin: res.Repo, pulls: filepath.Join(dir, "pulls")}
	if res.PR, err = f.Publish(ctx, r, t, p); err != nil {
		return res, err
	}
	res.PRFile = p.file
	return res, nil
}

// exampleRepo makes the repository the demo works on at dir: a script that greets the world and its test.
func exampleRepo(ctx context.Context, dir string) error {
	files := map[string]string{
		"README.md": "# greet\n\n`sh greet.sh` greets the world. `sh test.sh` checks it.\n",
		"greet.sh":  "#!/bin/sh\necho \"Hello, world!\"\n",
		"test.sh":   "#!/bin/sh\nset -e\ntest \"$(sh greet.sh)\" = \"Hello, world!\"\necho \"greet.sh greets as it should\"\n",
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"add", "."},
		{"-c", "user.name=kamar demo", "-c", "user.email=demo@example.com", "commit", "--quiet", "-m", "Greet the world"}} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// local publishes on this computer: it pushes the task's branch to the example repository, and opens its pull
// request as a file in pulls/, numbered from 1.
type local struct {
	origin, pulls, file string
}

// Public says the example repository is private: no one but the user reads what kamar writes in it.
func (p *local) Public(context.Context) (bool, error) { return false, nil }

func (p *local) Push(ctx context.Context, w repo.Worktree) error {
	return w.Push(ctx, p.origin, "")
}

func (p *local) OpenPR(_ context.Context, pr github.PR) (github.Opened, error) {
	if err := os.MkdirAll(p.pulls, 0o755); err != nil {
		return github.Opened{}, err
	}
	for n := 1; ; n++ {
		path := filepath.Join(p.pulls, fmt.Sprintf("%d.md", n))
		state := "open"
		if pr.Draft {
			state = "draft"
		}
		text := fmt.Sprintf("# %s\n\n%s wants to merge %s into %s\n\n%s\n", pr.Title, state, pr.Head, pr.Base, pr.Body)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return github.Opened{}, err
		}
		_, err = file.WriteString(text)
		if cerr := file.Close(); err == nil {
			err = cerr
		}
		p.file = path
		return github.Opened{Number: n, URL: "file://" + filepath.ToSlash(path)}, err
	}
}
