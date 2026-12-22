package factory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

// publicTask runs a task of a Linear issue whose agent commits its change and leaves part of it uncommitted, on a
// repository visibility says of, and publishes it on p.
func publicTask(t *testing.T, visibility func(context.Context, string) (bool, error), p *fakePublisher) (Report, Task) {
	return markedTask(t, visibility, p, false)
}

// markedTask is publicTask on a repository kamar.yaml marks public, or not.
func markedTask(t *testing.T, visibility func(context.Context, string) (bool, error), p *fakePublisher, marked bool) (Report, Task) {
	t.Helper()
	fk := newFake(t)
	fk.set(t, "implementer", `echo hello >> README.md && git commit --quiet -am "Greet readers in the README" && echo more > left.txt`)
	f := fk.factory(t, true)
	f.Address = func() string { return "https://kamar.example.com" }
	f.Visibility = visibility
	task := Task{ID: "c0ffee12", Issue: "ENG-7", Source: source(t), Text: "Make the README say hello\n\nAcme's onboarding needs it, as Bob said.",
		Gates: []gates.Gate{{Name: "readme", Command: "grep -q hello README.md"}}, MarkedPublic: marked}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if _, err := f.Publish(context.Background(), r, task, p); err != nil {
		t.Fatal(err)
	}
	return r, task
}

// internal is what a public repository must not read of a task: its text, its id, its issue's line, kamar and where it is.
func internal(t *testing.T, what, text string, task Task) {
	t.Helper()
	for _, bad := range []string{"README say hello", "Acme", "Bob", task.ID, "Fixes", "kamar", "Kamar", "kamar.example.com", "Task:"} {
		if strings.Contains(text, bad) {
			t.Errorf("the %s says %q:\n%s", what, bad, text)
		}
	}
}

func TestATaskOnAPublicRepositoryNamesNothingInternal(t *testing.T) {
	p := &fakePublisher{public: true}
	r, task := publicTask(t, func(context.Context, string) (bool, error) { return true, nil }, p)
	if !r.Public || r.Description != "The README now greets its readers." {
		t.Fatalf("report: public %v, description %q", r.Public, r.Description)
	}
	internal(t, "title", p.pr.Title, task)
	internal(t, "description", p.pr.Body, task)
	internal(t, "branch", p.pushed, task)
	internal(t, "pull request's head", p.pr.Head, task)
	messages := git(t, r.Worktree.Dir, "log", "--format=%B", "origin/main..HEAD")
	internal(t, "commits", messages, task)
	if p.pr.Title != "Greet readers in the README" || !p.pr.Draft {
		t.Errorf("pr = %+v", p.pr)
	}
	if want := "The README now greets its readers.\n\n## Checks\n\n- readme: passed\n"; p.pr.Body != want {
		t.Errorf("the description:\n%s\nwant:\n%s", p.pr.Body, want)
	}
	if want := PublicBranchOf(task.ID, task.Issue); p.pushed != want || p.pr.Head != want || !strings.Contains(want, "eng-7") {
		t.Errorf("pushed %q with head %q, want %q", p.pushed, p.pr.Head, want)
	}
	if !strings.Contains(messages, publicLeftoversSubject) {
		t.Errorf("kamar did not commit what the agent left:\n%s", messages)
	}
	if r.Commits[len(r.Commits)-1] != publicLeftoversSubject {
		t.Errorf("commits = %q", r.Commits)
	}

	r.NeedsHuman, r.Why = true, "the reviewer still finds problems after 2 rounds"
	pr := Factory{}.PullRequest(r, task, true)
	if pr.Title != "Greet readers in the README" || !pr.Draft || strings.Contains(pr.Body, "reviewer") {
		t.Errorf("needing a person: %+v", pr)
	}
}

func TestAPrivateRepositoryMarkedPublicNamesNothingInternal(t *testing.T) {
	p := &fakePublisher{}
	asked := 0
	r, task := markedTask(t, func(context.Context, string) (bool, error) { asked++; return false, nil }, p, true)
	if !r.Public || r.Description != "The README now greets its readers." {
		t.Fatalf("report: public %v, description %q", r.Public, r.Description)
	}
	if asked != 0 {
		t.Errorf("kamar asked GitHub %d times about a repository marked public", asked)
	}
	internal(t, "title", p.pr.Title, task)
	internal(t, "description", p.pr.Body, task)
	internal(t, "branch", p.pushed, task)
	messages := git(t, r.Worktree.Dir, "log", "--format=%B", "origin/main..HEAD")
	internal(t, "commits", messages, task)
	if want := "The README now greets its readers.\n\n## Checks\n\n- readme: passed\n"; p.pr.Body != want {
		t.Errorf("the description:\n%s\nwant:\n%s", p.pr.Body, want)
	}
	if want := PublicBranchOf(task.ID, task.Issue); p.pushed != want || p.pr.Head != want || !strings.HasPrefix(want, "change/") {
		t.Errorf("pushed %q with head %q, want %q", p.pushed, p.pr.Head, want)
	}
	if !PublicOn(context.Background(), p, true) || PublicOn(context.Background(), p, false) {
		t.Error("PublicOn does not go by the mark before GitHub")
	}
}

func TestWritesPublicGoesByTheMarkThenGitHub(t *testing.T) {
	says := func(public bool, err error) func() (bool, error) { return func() (bool, error) { return public, err } }
	for _, c := range []struct {
		marked   bool
		onGitHub func() (bool, error)
		want     bool
	}{
		{true, says(false, nil), true},
		{true, nil, true},
		{false, says(false, nil), false},
		{false, says(true, nil), true},
		{false, says(false, errors.New("github: 502")), true},
		{false, nil, false},
	} {
		if got := WritesPublic(c.marked, c.onGitHub); got != c.want {
			t.Errorf("WritesPublic(%v, %v) = %v", c.marked, c.onGitHub != nil, got)
		}
	}
}

func TestARepositoryOfUnknownVisibilityIsPublic(t *testing.T) {
	p := &fakePublisher{unknown: true}
	r, task := publicTask(t, func(context.Context, string) (bool, error) { return false, errors.New("github: 502") }, p)
	if !r.Public || !PublicBranch(r.Worktree.Branch) {
		t.Errorf("the task's branch is %q", r.Worktree.Branch)
	}
	internal(t, "description", p.pr.Body, task)
	internal(t, "branch", p.pr.Head, task)
	if !strings.HasPrefix(p.pr.Body, "The README now greets its readers.\n") {
		t.Errorf("the description:\n%s", p.pr.Body)
	}

	// A publisher that cannot say whether its repository is public publishes for anyone to read.
	var open struct{ Publisher }
	if !PublicOn(context.Background(), open, false) {
		t.Error("a publisher with no visibility counts as private")
	}
}

func TestATaskOnAPrivateRepositoryIsPublishedWithItsDescriptionAndItsTask(t *testing.T) {
	p := &fakePublisher{}
	r, _ := publicTask(t, func(context.Context, string) (bool, error) { return false, nil }, p)
	if r.Public || r.Template || r.Description != "The README now greets its readers." || r.Describe == nil {
		t.Errorf("report: public %v, template %v, description %q", r.Public, r.Template, r.Description)
	}
	// The agent's description of the branch goes on top, with the task as it was asked below it; with no title from the
	// agent, the pull request's is its main commit.
	if p.pushed != "kamar/c0ffee12-eng-7" || p.pr.Title != "Greet readers in the README" ||
		!strings.HasPrefix(p.pr.Body, "The README now greets its readers.\n\nFixes ENG-7\n\n## The task, as it was asked\n\nMake the README say hello\n\nAcme's onboarding needs it, as Bob said.\n") {
		t.Errorf("published %q as %+v", p.pushed, p.pr)
	}
	if others, _ := kamarParts(p.pr.Body); others != "The README now greets its readers.\n\nFixes ENG-7" {
		t.Errorf("of what kamar wrote, %q is not its own", others)
	}
	for _, want := range []string{"Make the README say hello", "Fixes ENG-7", "## What the agent says", "- readme: `grep -q hello README.md` passed",
		"kamar task c0ffee12", "https://kamar.example.com/tasks/c0ffee12"} {
		if !strings.Contains(p.pr.Body, want) {
			t.Errorf("the body lacks %q:\n%s", want, p.pr.Body)
		}
	}
	if msg := git(t, r.Worktree.Dir, "log", "-1", "--format=%B"); !strings.Contains(msg, leftoversSubject+"\n\nTask: Make the README say hello") {
		t.Errorf("kamar's commit:\n%s", msg)
	}
}

func TestAPublicBranchIsKnownForATask(t *testing.T) {
	for _, issue := range []string{"", "ENG-245", "acme/api#3"} {
		b := PublicBranchOf("ab12cd34", issue)
		if !PublicBranch(b) || strings.Contains(b, "ab12cd34") || strings.Contains(b, "kamar") {
			t.Errorf("PublicBranchOf(ab12cd34, %q) = %q", issue, b)
		}
		if _, ok := TaskOfBranch(b); ok {
			t.Errorf("%q passes for a private branch", b)
		}
	}
	if PublicBranchOf("ab12cd34", "") == PublicBranchOf("ab12cd35", "") || PublicBranch("change/readme") {
		t.Error("public branches are not told apart")
	}
}

func TestADescriptionIsWhatTheAgentMarked(t *testing.T) {
	for in, want := range map[string]string{
		"Here.\nDESCRIPTION\nFirst line.\n\nSecond.\nEND DESCRIPTION\nBye.": "First line.\n\nSecond.",
		"Only the text, for kamar.":                                         "",
		"Here.\nDESCRIPTION\nNo end, all of it.":                            "No end, all of it.",
		"":                                                                  "",
	} {
		if got := descriptionIn(in); got != want {
			t.Errorf("descriptionIn(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestABranchMadeForAPrivateRepositoryIsNotPushedOnceItIsPublic(t *testing.T) {
	for _, p := range []*fakePublisher{{public: true}, {unknown: true}} {
		fk := newFake(t)
		fk.set(t, "implementer", `echo hello >> README.md && git commit --quiet -am "Greet readers in the README" && echo more > left.txt`)
		f := fk.factory(t, false)
		f.Visibility = func(context.Context, string) (bool, error) { return false, nil }
		task := Task{ID: "c0ffee12", Issue: "ENG-7", Source: source(t), Text: "Make the README say hello"}
		r, err := f.Run(context.Background(), task)
		if err != nil || !r.Done() || r.Public {
			t.Fatalf("report = %+v, %v", r, err)
		}
		if _, err := f.Publish(context.Background(), r, task, p); !errors.Is(err, ErrMadePrivate) || p.pushed != "" || p.pr.Head != "" {
			t.Errorf("public %v, unknown %v: Publish = %v, pushed %q, opened %+v", p.public, p.unknown, err, p.pushed, p.pr)
		}
	}
}

func TestOnlyKamarsOwnCommitsAreSkippedInATitle(t *testing.T) {
	r := doneReport()
	r.Commits = []string{"Add remaining changes to the pager", "fix the pager"}
	if title := (Factory{}).PullRequest(r, Task{Text: "Fix the pager"}, false).Title; title != "Add remaining changes to the pager" {
		t.Errorf("private title = %q", title)
	}
	r.Commits = []string{publicLeftoversSubject, "Add remaining changes to the pager"}
	if title := (Factory{}).PullRequest(r, Task{Text: "Fix the pager"}, true).Title; title != "Add remaining changes to the pager" {
		t.Errorf("public title = %q", title)
	}
}

func TestAPublicPullRequestWithNoDescriptionSaysItsMainCommit(t *testing.T) {
	r := doneReport()
	r.Commits = []string{publicLeftoversSubject, "Make the pager skip no page"}
	if body := (Factory{}).PullRequest(r, Task{Text: "Fix the pager"}, true).Body; body != "Make the pager skip no page\n\n## Checks\n\n- test: passed\n" {
		t.Errorf("the description:\n%s", body)
	}
}

func TestAPublicPullRequestLinksOnlyAnIssueOfItsOwnRepository(t *testing.T) {
	r := Report{Title: "Greet readers", Description: "The README now greets its readers."}
	for name, c := range map[string]struct {
		task Task
		want string
	}{
		"its own":            {Task{Issue: "acme/api#7"}, "\nFixes acme/api#7\n"},
		"another repository": {Task{Issue: "acme/plans#7"}, ""},
		"of Linear":          {Task{Issue: "ENG-7"}, ""},
		"links turned off":   {Task{Issue: "acme/api#7", NoFixes: true}, ""},
	} {
		c.task.Source = "https://github.com/acme/api.git"
		if body := (Factory{}).PullRequest(r, c.task, true).Body; body != r.Description+"\n"+c.want {
			t.Errorf("%s: the description is\n%s", name, body)
		}
	}
}
