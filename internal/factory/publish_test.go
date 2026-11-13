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

func TestPublishOpensADraftForADoneTask(t *testing.T) {
	r := Report{ID: "ab12", Worktree: repo.Worktree{Branch: "kamar/ab12", Base: "origin/main"}, Commits: []string{"add x"},
		Agent: agent.Result{Text: "Added x."}, Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test", Command: "go test ./..."}, OK: true}}}
	task := Task{Text: "Add x to the README\n\nIt should say hello."}
	p := &fakePublisher{}
	pr, err := Factory{}.Publish(context.Background(), r, task, p)
	if err != nil || pr.Number != 3 {
		t.Fatalf("Publish = %+v, %v", pr, err)
	}
	if p.pushed != "kamar/ab12" || p.pr.Head != "kamar/ab12" || p.pr.Base != "main" || !p.pr.Draft || p.pr.Title != "add x" {
		t.Errorf("published %q as %+v", p.pushed, p.pr)
	}
	for _, want := range []string{"It should say hello.", "## What the agent says\n\nAdded x.", "- test: `go test ./...` passed", "kamar task ab12"} {
		if !strings.Contains(p.pr.Body, want) {
			t.Errorf("the body lacks %q:\n%s", want, p.pr.Body)
		}
	}
	if strings.Contains(strings.ToLower(p.pr.Body), "claude") {
		t.Errorf("the body credits Claude:\n%s", p.pr.Body)
	}
}

func TestAPullRequestOfSeveralCommitsIsTitledAsTheTask(t *testing.T) {
	r := Report{Worktree: repo.Worktree{Branch: "kamar/1", Base: "origin/main"}, Commits: []string{"one", "two"}}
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
	r := Report{Commits: []string{"x"}, Gates: []gates.Outcome{{OK: false}}}
	if _, err := (Factory{}).Publish(context.Background(), r, Task{Text: "x"}, p); !errors.Is(err, ErrNotDone) || p.pushed != "" {
		t.Errorf("Publish = %v, pushed %q", err, p.pushed)
	}
}
