package factory

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

// configured are agents that each run with a model of their own name and an effort of their own.
var configured = config.Agents{
	Plan: config.AgentRun{Model: "m-plan", Effort: "low"}, Task: config.AgentRun{Model: "m-task", Effort: "high"},
	Trial: config.AgentRun{Model: "m-trial", Effort: "low"}, Reviewer: config.AgentRun{Model: "m-reviewer", Effort: "max"},
	Learn: config.AgentRun{Model: "m-learn", Effort: "medium"}, Notes: config.AgentRun{Model: "m-notes", Effort: "xhigh"},
	Librarian: config.AgentRun{Model: "m-librarian", Effort: "high"}, FixNotes: config.AgentRun{Model: "m-fix", Effort: "low"},
	Briefs: config.AgentRun{Model: "m-briefs", Effort: "high"}, Strange: config.AgentRun{Model: "m-strange", Effort: "xhigh"},
}

// lines are the arguments a claude double wrote, one a line.
func lines(args string) []string { return strings.Split(strings.TrimSpace(args), "\n") }

func TestEachAgentOfATaskRunsWithItsModelAndEffortAlsoInTheSessionItGoesOn(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "learned", threeNotes)
	f := fk.factory(t, true)
	f.Agents = func() config.Agents { return configured }
	f.Learn = func() bool { return true }
	f.ReviewNotes = func() bool { return true }
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Verify: "open work.txt",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}, Brain: map[string]string{"projects/x/work.md": "---\nname: work\n---\nA log.\n"}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v", r)
	}
	effortOf := map[string]string{}
	for _, name := range config.AgentNames {
		run := configured.Of(name)
		effortOf[run.Model] = run.Effort
	}
	seen, resumed := map[string]bool{}, map[string]bool{}
	runs := 0
	for n := 1; ; n++ {
		data, err := os.ReadFile(filepath.Join(fk.state, "args-"+strconv.Itoa(n)))
		if err != nil {
			break
		}
		runs++
		args := string(data)
		model, effort := flag(lines(args), "--model"), flag(lines(args), "--effort")
		if want, ok := effortOf[model]; !ok || effort != want {
			t.Errorf("run %d ran with --model %q --effort %q", n, model, effort)
		}
		seen[model] = true
		if flag(lines(args), "--resume") != "" {
			resumed[model] = true
		}
	}
	for _, m := range []string{"m-task", "m-trial", "m-reviewer", "m-learn", "m-notes"} {
		if !seen[m] {
			t.Errorf("no run with %s among %d: %v", m, runs, seen)
		}
	}
	for _, m := range []string{"m-task", "m-trial", "m-learn"} {
		if !resumed[m] {
			t.Errorf("no run that went on in the task's session with %s: %v", m, resumed)
		}
	}

	want := func(what string, res *agent.Result, who, phase string, round int) {
		t.Helper()
		run := configured.Of(who)
		if res == nil || res.Agent != who || res.Phase != phase || res.Round != round || res.Model != run.Model || res.Effort != run.Effort {
			t.Errorf("%s kept %+v, want %s %s %d %s %s", what, res, who, phase, round, run.Model, run.Effort)
		}
	}
	for i, rd := range r.Rounds {
		want("round's agent", &rd.Agent, config.AgentTask, "implement", i+1)
		want("trial", rd.Trial, config.AgentTrial, "verify", i+1)
		want("review", &rd.Review.Agent, config.AgentReviewer, "review", i+1)
	}
	want("learning", r.Learn, config.AgentLearn, "learn", 0)
	want("reviewer of the notes", r.NoteReview, config.AgentNotes, "notes", 0)
}

func TestWithoutAConfigurationTheAgentsRunAsBefore(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", threeNotes)
	f := fk.factory(t, true)
	f.Learn = func() bool { return true }
	f.ReviewNotes = func() bool { return true }
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Brain: map[string]string{"projects/x/work.md": "---\nname: work\n---\nA log.\n"}})
	if err != nil || !r.Done() || r.NoteReview == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// The agent, the reviewer, the pull request's title and description, learning and the reviewer of the notes.
	for n, effort := range []string{"medium", "medium", "medium", "medium", "xhigh"} {
		args := fk.get(t, "args-"+strconv.Itoa(n+1))
		if flag(lines(args), "--model") != "claude-opus-5-5" || flag(lines(args), "--effort") != effort {
			t.Errorf("run %d ran with --model %q --effort %q, want claude-opus-5-5 %s", n+1, flag(lines(args), "--model"), flag(lines(args), "--effort"), effort)
		}
	}
	if r.Rounds[0].Agent.Model != "claude-opus-5-5" || r.Rounds[0].Agent.Effort != "medium" || r.NoteReview.Effort != "xhigh" {
		t.Errorf("the runs kept %+v and %+v", r.Rounds[0].Agent, r.NoteReview)
	}
}

func TestEveryRunOfTheFactoryTakesItsAgentsModelAndEffort(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	os.WriteFile(bin, []byte(`#!/bin/sh
cat > /dev/null
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > `+dir+`/args
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"s","num_turns":1,"structured_output":{"headline":"h","summary":"s","groups":[],"risks":[],"decisions":[],"notices":[]}}'
`), 0o755)
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, Agents: func() config.Agents { return configured }}
	ran := func() (string, string) {
		data, _ := os.ReadFile(filepath.Join(dir, "args"))
		return flag(lines(string(data)), "--model"), flag(lines(string(data)), "--effort")
	}
	for _, c := range []struct {
		name, who, phase string
		round            int
	}{
		{"plan-1", config.AgentPlan, "plan", 0}, {"plan-2-paths", config.AgentPlan, "plan", 0},
		{"implement-1", config.AgentTask, "implement", 1}, {"implement-2-3", config.AgentTask, "implement", 2},
		{"verify-2", config.AgentTrial, "verify", 2}, {"review-3", config.AgentReviewer, "review", 3},
		{"review-3-confirm", config.AgentReviewer, "review", 3},
		{"learn", config.AgentLearn, "learn", 0}, {"learn-consolidate", config.AgentLearn, "learn-consolidate", 0},
		{"describe", config.AgentLearn, "describe", 0}, {"notes", config.AgentNotes, "notes", 0},
		{"brief", config.AgentBriefs, "brief", 0}, {"detect", config.AgentStrange, "detect", 0},
	} {
		res, _, err := f.run(context.Background(), Task{}, "x", c.name, agent.Spec{Prompt: "go", Resume: "s"}, repo.Worktree{Dir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		want := configured.Of(c.who)
		if model, effort := ran(); model != want.Model || effort != want.Effort {
			t.Errorf("%s ran with --model %q --effort %q, want those of %s: %+v", c.name, model, effort, c.who, want)
		}
		if res.Agent != c.who || res.Phase != c.phase || res.Round != c.round || res.Model != want.Model || res.Effort != want.Effort {
			t.Errorf("%s kept %s %s %d %s %s", c.name, res.Agent, res.Phase, res.Round, res.Model, res.Effort)
		}
	}
	if _, err := f.ReleaseNotes(context.Background(), ReleaseInput{Repo: "acme/api", Name: "v1", Pulls: []ReleasePull{{Number: 1, Title: "t"}}}); err != nil {
		t.Fatal(err)
	}
	if model, effort := ran(); model != "m-strange" || effort != "xhigh" {
		t.Errorf("the notes of a release ran with %q %q", model, effort)
	}
	_, _ = f.ReviewInbox(context.Background(), ReviewInput{Items: []ReviewItem{{ID: "pull:1", Kind: "pull", Title: "t"}}})
	if model, effort := ran(); model != "m-strange" || effort != "xhigh" {
		t.Errorf("the review of the inbox ran with %q %q", model, effort)
	}

	f.Model, f.Effort = "sonnet", "low"
	if _, _, err := f.run(context.Background(), Task{}, "x", "review-1", agent.Spec{Prompt: "go"}, repo.Worktree{Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if model, effort := ran(); model != "sonnet" || effort != "low" {
		t.Errorf("--model and --effort of the command did not win: %q %q", model, effort)
	}
}
