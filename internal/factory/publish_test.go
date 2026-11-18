package factory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

type fakePublisher struct {
	pushed string
	pr     github.PR
}

func (p *fakePublisher) Push(_ context.Context, w repo.Worktree) error {
	p.pushed = w.Branch
	return nil
}

func (p *fakePublisher) OpenPR(_ context.Context, pr github.PR) (github.Opened, error) {
	p.pr = pr
	return github.Opened{Number: 3, URL: "https://github.com/acme/api/pull/3"}, nil
}

func doneReport() Report {
	return Report{ID: "ab12", Worktree: repo.Worktree{Branch: "kamar/ab12", Base: "origin/main"}, Commits: []string{"add x"},
		Rounds: []Round{{Number: 1, Agent: agent.Result{Text: "Added x."},
			Gates:  []gates.Outcome{{Gate: gates.Gate{Name: "test", Command: "go test ./..."}, OK: true}},
			Review: &Review{Summary: "Does what it says.", Findings: []Finding{{File: "README.md", Line: 3, Severity: "minor", Problem: "a typo"}}}}}}
}

func TestPublishOpensADraftForADoneTask(t *testing.T) {
	p := &fakePublisher{}
	pr, err := Factory{}.Publish(context.Background(), doneReport(), Task{Text: "Add x to the README\n\nIt should say hello."}, p)
	if err != nil || pr.Number != 3 {
		t.Fatalf("Publish = %+v, %v", pr, err)
	}
	if p.pushed != "kamar/ab12" || p.pr.Head != "kamar/ab12" || p.pr.Base != "main" || !p.pr.Draft || p.pr.Title != "add x" {
		t.Errorf("published %q as %+v", p.pushed, p.pr)
	}
	for _, want := range []string{"It should say hello.", "## What the agent says\n\nAdded x.", "## Review\n\nDoes what it says.",
		"- [minor] README.md:3: a typo", "- test: `go test ./...` passed", "kamar task ab12", "in 1 round."} {
		if !strings.Contains(p.pr.Body, want) {
			t.Errorf("the body lacks %q:\n%s", want, p.pr.Body)
		}
	}
	if strings.Contains(strings.ToLower(p.pr.Body), "claude") || strings.Contains(p.pr.Body, "Needs a human") {
		t.Errorf("the body:\n%s", p.pr.Body)
	}
}

func TestATaskThatNeedsAHumanGetsAMarkedDraft(t *testing.T) {
	r := doneReport()
	r.NeedsHuman, r.Why = true, "the reviewer still finds problems after 2 rounds"
	r.Rounds[0].Review.Findings[0].Severity = "major"
	p := &fakePublisher{}
	if _, err := (Factory{}).Publish(context.Background(), r, Task{Text: "Add x"}, p); err != nil {
		t.Fatal(err)
	}
	if p.pr.Title != "[needs human] add x" || !p.pr.Draft {
		t.Errorf("pr = %+v", p.pr)
	}
	if !strings.Contains(p.pr.Body, "## Needs a human\n\nThe reviewer still finds problems after 2 rounds.") || !strings.Contains(p.pr.Body, "[major] README.md:3") {
		t.Errorf("the body:\n%s", p.pr.Body)
	}
}

func TestAPullRequestOfSeveralCommitsIsTitledAsTheTask(t *testing.T) {
	r := doneReport()
	r.Commits = []string{"one", "two"}
	p := &fakePublisher{}
	if _, err := (Factory{}).Publish(context.Background(), r, Task{Text: strings.Repeat("Make the README say hello ", 5)}, p); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.pr.Title, "Make the README say hello") || len([]rune(p.pr.Title)) > 72 || !strings.HasSuffix(p.pr.Title, "…") {
		t.Errorf("title = %q", p.pr.Title)
	}
}

func TestPublishRefusesATaskThatIsNotDone(t *testing.T) {
	p := &fakePublisher{}
	r := Report{Commits: []string{"x"}, Rounds: []Round{{Gates: []gates.Outcome{{OK: false}}}}}
	if _, err := (Factory{}).Publish(context.Background(), r, Task{Text: "x"}, p); !errors.Is(err, ErrNotDone) || p.pushed != "" {
		t.Errorf("Publish = %v, pushed %q", err, p.pushed)
	}
}

func TestThePullRequestSpeaksTheUsersLanguage(t *testing.T) {
	r := Report{ID: "t1", Worktree: repo.Worktree{Branch: "kamar/t1", Base: "origin/main"},
		Rounds: []Round{{Number: 1, Agent: agent.Result{Text: "Cambié el paginador."}, Review: &Review{Summary: "Bien."}}}}
	es := prBody(r, Task{Text: "Arregla el paginador"}, "español", "")
	for _, want := range []string{"## Lo que dice el agente", "Cambié el paginador.", "## Revisión", "Sin hallazgos.", "Trabajo de kamar t1, rama kamar/t1 desde main, en 1 ronda."} {
		if !strings.Contains(es, want) {
			t.Errorf("in Spanish, the body lacks %q:\n%s", want, es)
		}
	}
	if en := prBody(r, Task{Text: "Fix the pager"}, "", ""); !strings.Contains(en, "## What the agent says") || !strings.Contains(en, "in 1 round.") {
		t.Errorf("with no language, the body is not in English:\n%s", en)
	}
	f := Factory{Language: func() string { return "español" }}
	if line := f.writeIn("Write your final summary in %s."); line != "\nWrite your final summary in español.\n" {
		t.Errorf("the prompt's line = %q", line)
	}
	if (Factory{}).writeIn("x %s") != "" {
		t.Error("a factory with no language asked for one")
	}
}
