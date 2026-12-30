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

// fakePublisher publishes on a private repository, or on a public one when public says so, or on one GitHub would not
// say of when unknown does.
type fakePublisher struct {
	pushed  string
	pr      github.PR
	public  bool
	unknown bool
}

func (p *fakePublisher) Public(context.Context) (bool, error) {
	if p.unknown {
		return false, errors.New("github: 502")
	}
	return p.public, nil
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

func TestAPullRequestIsTitledAsItsFirstCommitWhole(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	subject := "feat(factory): " + strings.TrimSpace(strings.Repeat("a subject longer than a pull request title used to be ", 2))
	fk.set(t, "implementer", `n=$(cat "`+fk.state+`/count"); echo "change $n" >> work.txt && git add work.txt && `+
		`if [ "$n" = 1 ]; then git commit --quiet -m "`+subject+`"; else git commit --quiet -m "fix(factory): what review $n found"; fi`)
	fk.set(t, "verdict-1", "major")
	f := fk.factory(t, true)
	task := Task{Source: source(t), Text: "Make the README say hello\n\nWith detail."}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Commits) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if title := f.PullRequest(r, task, false).Title; title != subject {
		t.Errorf("title = %q", title)
	}

	task.Prior, task.Reply = &r, "Add one more line."
	r2, err := f.Run(context.Background(), task)
	if err != nil || len(r2.Commits) != 3 {
		t.Fatalf("after going on: %+v, %v", r2, err)
	}
	if title := f.PullRequest(r2, task, false).Title; title != subject {
		t.Errorf("after going on, title = %q", title)
	}
	r2.NeedsHuman = true
	if title := f.PullRequest(r2, task, false).Title; title != "[needs human] "+subject {
		t.Errorf("needing a human, title = %q", title)
	}
}

func TestAPullRequestOfOnlyKamarsCommitsIsTitledAsTheTask(t *testing.T) {
	r := doneReport()
	r.Commits = []string{leftoversSubject}
	if title := (Factory{}).PullRequest(r, Task{Text: "Make the README say hello\nmore"}, false).Title; title != "Make the README say hello" {
		t.Errorf("title = %q", title)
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
	es := prBody(r, Task{Text: "Arregla el paginador"}, "español", "", nil)
	for _, want := range []string{"## Lo que dice el agente", "Cambié el paginador.", "## Revisión", "Sin hallazgos.", "Trabajo de kamar t1, rama kamar/t1 desde main, en 1 ronda."} {
		if !strings.Contains(es, want) {
			t.Errorf("in Spanish, the body lacks %q:\n%s", want, es)
		}
	}
	if en := prBody(r, Task{Text: "Fix the pager"}, "", "", nil); !strings.Contains(en, "## What the agent says") || !strings.Contains(en, "in 1 round.") {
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

func TestThePullRequestOfATaskOfAnIssueLinksIt(t *testing.T) {
	r := doneReport()
	body := (Factory{}).PullRequest(r, Task{Issue: "ENG-1", Text: "Fix the pager\n\nIt skips a page."}, false).Body
	if !strings.HasPrefix(body, "Fix the pager\n\nIt skips a page.\n\nFixes ENG-1\n") {
		t.Errorf("the body:\n%s", body)
	}
	if body := (Factory{}).PullRequest(r, Task{Issue: "ENG-1", Text: "Fix the pager\n\nFixes ENG-1"}, false).Body; strings.Count(body, "Fixes ENG-1") != 1 {
		t.Errorf("a task that links its issue already links it again:\n%s", body)
	}
	if body := (Factory{}).PullRequest(r, Task{Issue: "acme/api#12", Text: "Fix the pager"}, false).Body; !strings.HasPrefix(body, "Fix the pager\n\nFixes acme/api#12\n") {
		t.Errorf("the body of a task of a GitHub issue:\n%s", body)
	}
	if body := (Factory{}).PullRequest(r, Task{Text: "Fix the pager"}, false).Body; strings.Contains(body, "Fixes") {
		t.Errorf("a task with no issue links one:\n%s", body)
	}
}
