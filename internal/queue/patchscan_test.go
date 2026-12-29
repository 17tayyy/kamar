package queue

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// tokenTail is the part of a GitHub token the fake agents below write after its prefix, which they put together
// themselves, so that this file holds no credential's shape.
const tokenTail = "R7kQ2mX9vL4pT8wN3bY6cJ1hF5dS0aZeUiOq"

// writesToken is what a fake agent runs to leave a file with a GitHub token in it, on its third line.
const writesToken = `printf 'package config\n\nconst token = "%s%s"\n' gh "p_` + tokenTail + `" > config.go`

func TestABranchThatAddsASecretIsNotPushed(t *testing.T) {
	s, f := setup(t, writesToken)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add the config", WantsPR: true})
	s.Start(task.ID)
	_, err := e.Run(context.Background(), task, nil)
	if err == nil || !strings.Contains(err.Error(), "looks like a secret") {
		t.Fatalf("Run = %v", err)
	}
	got, _ := s.Get(task.ID)
	if p.pushed != 0 || p.opened != 0 || got.PRNumber != 0 {
		t.Fatalf("a branch with a secret went out: pushed %d, opened %d, task = %+v", p.pushed, p.opened, got)
	}
	if got.State != store.NeedsHuman || !strings.Contains(got.Error, "config.go:3 (GitHub token)") {
		t.Errorf("the task = %s, %q: it should need a person and say where the secret is", got.State, got.Error)
	}
	if strings.Contains(got.Error, tokenTail) {
		t.Errorf("the secret itself is in why the task stopped: %q", got.Error)
	}
}

func TestAPullRequestSaysWhatItsBranchChangesInCIDependenciesAndURLs(t *testing.T) {
	s, f := setup(t, `mkdir -p .github/workflows
printf 'on: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n' > .github/workflows/ci.yml
printf 'module example.com/app\n\ngo 1.27\n\nrequire github.com/acme/left v1.2.3\n' > go.mod
printf 'package app\n\nconst api = "https://api.acme.dev/v1"\nconst local = "http://localhost:8080"\n' > api.go`)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Call the API", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Done || got.PRNumber != 9 || p.pushed != 1 {
		t.Fatalf("the task = %s, PR %d, pushed %d, %q", got.State, got.PRNumber, p.pushed, got.Error)
	}
	for _, want := range []string{"## Before merging, look at", "- CI it changes:\n  - `.github/workflows/ci.yml`",
		"- What it adds to the dependencies:\n", "  - `go.mod: require github.com/acme/left v1.2.3`",
		"- URLs it adds:\n  - `https://api.acme.dev/v1`"} {
		if !strings.Contains(p.body, want) {
			t.Errorf("the pull request lacks %q:\n%s", want, p.body)
		}
	}
	if strings.Contains(p.body, "localhost") {
		t.Errorf("the pull request lists a URL that reaches nothing outside the computer:\n%s", p.body)
	}
}

func TestAPullRequestOfAPlainChangeHasNothingToLookAt(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	if p.pushed != 1 || strings.Contains(p.body, "Before merging") {
		t.Errorf("pushed %d; the pull request:\n%s", p.pushed, p.body)
	}
}

func TestARoundThatAddsASecretDoesNotPushIt(t *testing.T) {
	st := t.TempDir()
	s, f := setup(t, `n=$(( $(cat "`+st+`/n" 2>/dev/null || echo 0) + 1 )); echo $n > "`+st+`/n"
echo $n > "w$n.txt"
if [ $n -ge 2 ]; then `+writesToken+`; fi`)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add w1.txt", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Done || got.PRNumber != 9 || p.pushed != 1 {
		t.Fatalf("the first round = %s, PR %d, pushed %d", got.State, got.PRNumber, p.pushed)
	}
	if err := s.Answer(task.ID, "Add the config too."); err != nil {
		t.Fatal(err)
	}
	again, _, _ := s.Claim()
	if _, err := e.Run(context.Background(), again, nil); err == nil || !strings.Contains(err.Error(), "looks like a secret") {
		t.Fatalf("the round that added a secret = %v", err)
	}
	got, _ := s.Get(task.ID)
	if p.pushed != 1 || len(p.edited) != 0 {
		t.Errorf("the branch with a secret was pushed: pushed %d, edited %d", p.pushed, len(p.edited))
	}
	if got.State != store.NeedsHuman || !strings.Contains(got.Error, "updating its pull request") ||
		!strings.Contains(got.Error, "config.go:3 (GitHub token)") {
		t.Errorf("the task = %s, %q", got.State, got.Error)
	}
}

func TestATaskThatWeakensATestKeepsItInItsReportAndItsPullRequest(t *testing.T) {
	s, f := setup(t, `printf 'package app\n\nimport "testing"\n\nfunc TestLater(t *testing.T) {\n\tt.Skip("later")\n}\n' > app_test.go`)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add a test", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	var r factory.Report
	if err := json.Unmarshal(got.Report, &r); err != nil || got.State != store.Done || p.opened != 1 {
		t.Fatalf("the task = %s, opened %d, %v", got.State, p.opened, err)
	}
	// What automerge reads is the report as the store keeps it.
	if want := `app_test.go: t.Skip("later")`; r.Weakened == nil || !slices.Equal(r.Weakened.Skips, []string{want}) {
		t.Errorf("the report kept = %+v, not the skip it adds", r.Weakened)
	}
	if !strings.Contains(p.body, "## Tests it weakens\n\n- Skips it adds, or tests it runs alone:\n  - `app_test.go: t.Skip(\"later\")`") {
		t.Errorf("the pull request lacks the tests it weakens:\n%s", p.body)
	}
}

func TestATaskWhoseTestsKamarCannotReadSaysSo(t *testing.T) {
	r := factory.Report{Worktree: repo.Worktree{Dir: t.TempDir(), Base: "main"}}
	factory.CheckTests(context.Background(), &r)
	if !r.Weakened.Any() || r.Weakened.Unread == "" || !strings.HasPrefix(r.Weakened.Lines()[0], "tests kamar could not read: ") {
		t.Errorf("a worktree kamar cannot read = %+v", r.Weakened)
	}
}
