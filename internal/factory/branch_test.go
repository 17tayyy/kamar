package factory

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

func TestBranchOf(t *testing.T) {
	for _, c := range []struct{ issue, want string }{
		{"", "kamar/ab12"},
		{"ENG-245", "kamar/ab12-eng-245"},
		{" ENG-7 ", "kamar/ab12-eng-7"},
		{"acme/api#12", "kamar/ab12"},
	} {
		if got := BranchOf("ab12", c.issue); got != c.want {
			t.Errorf("BranchOf(ab12, %q) = %q, want %q", c.issue, got, c.want)
		}
		if id, ok := TaskOfBranch(c.want); !ok || id != "ab12" {
			t.Errorf("TaskOfBranch(%q) = %q, %v", c.want, id, ok)
		}
	}
	for _, b := range []string{"main", "ENG-12-fix-errors", "kamar/", "kamar/-x"} {
		if id, ok := TaskOfBranch(b); ok {
			t.Errorf("TaskOfBranch(%q) = %q", b, id)
		}
	}
}

// runAndPublish runs a task to done and publishes it, and says the branch it pushed and the head of its pull request.
func runAndPublish(t *testing.T, f Factory, task Task) (Report, *fakePublisher) {
	t.Helper()
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() {
		t.Fatalf("Run = %+v, %v", r, err)
	}
	p := &fakePublisher{}
	if _, err := f.Publish(context.Background(), r, task, p); err != nil {
		t.Fatal(err)
	}
	return r, p
}

func TestATaskOfALinearIssueOpensItsPullRequestFromABranchWithTheIssue(t *testing.T) {
	fk := newFake(t)
	f := fk.factory(t, true)
	src := source(t)
	r, p := runAndPublish(t, f, Task{Source: src, Issue: "ENG-245", Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	want := "kamar/" + r.ID + "-eng-245"
	if r.Worktree.Branch != want || p.pushed != want || p.pr.Head != want {
		t.Fatalf("branch %q, pushed %q, head %q; want %q", r.Worktree.Branch, p.pushed, p.pr.Head, want)
	}
	if got := git(t, r.Worktree.Dir, "branch", "--show-current"); got != want {
		t.Errorf("the worktree is on %q", got)
	}
	if id, ok := TaskOfBranch(p.pr.Head); !ok || id != r.ID {
		t.Errorf("TaskOfBranch(%q) = %q, %v", p.pr.Head, id, ok)
	}

	clone := repo.CloneDir(f.Data, src)
	if err := f.Cleanup(context.Background(), src, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.Worktree.Dir); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
	if got := git(t, clone, "branch", "--list", "kamar/*"); got != "" {
		t.Errorf("branches left in the clone: %q", got)
	}
}

func TestATaskWithoutALinearIssueKeepsItsBranch(t *testing.T) {
	t.Parallel()
	for _, issue := range []string{"", "acme/api#12"} {
		fk := newFake(t)
		f := fk.factory(t, false)
		src := source(t)
		r, p := runAndPublish(t, f, Task{Source: src, Issue: issue, Text: "Add work.txt",
			Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
		want := "kamar/" + r.ID
		if r.Worktree.Branch != want || p.pushed != want || p.pr.Head != want {
			t.Errorf("issue %q: branch %q, pushed %q, head %q; want %q", issue, r.Worktree.Branch, p.pushed, p.pr.Head, want)
		}
		if err := f.Cleanup(context.Background(), src, r.ID); err != nil {
			t.Fatal(err)
		}
		if got := git(t, repo.CloneDir(f.Data, src), "branch", "--list", "kamar/*"); got != "" {
			t.Errorf("issue %q: branches left in the clone: %q", issue, got)
		}
		if _, err := os.Stat(filepath.Join(f.Data, "worktrees", r.ID)); !os.IsNotExist(err) {
			t.Errorf("issue %q: the worktree is still there", issue)
		}
	}
}

func TestCleanupDeletesTheBranchOfALinearIssuesTaskWhateverItsWorktreeIsOn(t *testing.T) {
	fk := newFake(t)
	f := fk.factory(t, false)
	src := source(t)
	r, _ := runAndPublish(t, f, Task{Source: src, Issue: "ENG-245", Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	clone := repo.CloneDir(f.Data, src)
	git(t, r.Worktree.Dir, "switch", "--quiet", "--detach")
	git(t, clone, "branch", "kamar/"+r.ID+"x", "origin/main")
	git(t, clone, "branch", "kamar/other-eng-245", "origin/main")
	if err := f.Cleanup(context.Background(), src, r.ID); err != nil {
		t.Fatal(err)
	}
	if got := git(t, clone, "branch", "--list", "kamar/*", "--format=%(refname:short)"); got != "kamar/"+r.ID+"x\nkamar/other-eng-245" {
		t.Errorf("branches left in the clone: %q", got)
	}
}

func TestCleanupDeletesTheBranchOfATaskOnAPublicRepository(t *testing.T) {
	t.Parallel()
	for _, issue := range []string{"", "ENG-245"} {
		fk := newFake(t)
		f := fk.factory(t, false)
		f.Visibility = func(context.Context, string) (bool, error) { return true, nil }
		src := source(t)
		r, _ := runAndPublish(t, f, Task{ID: "ab12cd34", Source: src, Issue: issue, Text: "Add work.txt"})
		if want := PublicBranchOf("ab12cd34", issue); r.Worktree.Branch != want {
			t.Fatalf("issue %q: branch %q, want %q", issue, r.Worktree.Branch, want)
		}
		clone := repo.CloneDir(f.Data, src)
		git(t, clone, "branch", PublicBranchOf("ab12cd35", issue), "origin/main")
		if err := f.Cleanup(context.Background(), src, r.ID); err != nil {
			t.Fatal(err)
		}
		if got := git(t, clone, "branch", "--list", "change/*", "--format=%(refname:short)"); got != PublicBranchOf("ab12cd35", issue) {
			t.Errorf("issue %q: branches left in the clone: %q", issue, got)
		}
	}
}
