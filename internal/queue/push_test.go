package queue

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// gitPublisher pushes for real, to a bare repository that stands for GitHub, where the pull request's head is the
// branch it pushed; the rest is fakePublisher's.
type gitPublisher struct {
	*fakePublisher
	upstream string
	// refuse, when set, is why every push fails, as GitHub refusing it.
	refuse error
}

func (p *gitPublisher) Push(ctx context.Context, w repo.Worktree) error {
	if p.refuse != nil {
		return p.refuse
	}
	if err := w.Push(ctx, p.upstream, ""); err != nil {
		return err
	}
	return p.fakePublisher.Push(ctx, w)
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// rebasingTask is a task whose agent adds a file in its first round and, in the next ones, rebases its branch on its
// repository's main before it adds another, as an agent asked to bring its branch up to date does. It returns the
// task, done and published, the exec that ran it, its source, and the bare repository its branch went to.
func rebasingTask(t *testing.T) (*store.Store, Exec, store.Task, string, *gitPublisher) {
	t.Helper()
	st := t.TempDir()
	s, f := setup(t, `n=$(( $(cat "`+st+`/n" 2>/dev/null || echo 0) + 1 )); echo $n > "`+st+`/n"
if [ $n -ge 2 ]; then git fetch --quiet origin main && git -c user.name=t -c user.email=t@t rebase --quiet origin/main; fi
echo $n > "w$n.txt"`)
	upstream := filepath.Join(t.TempDir(), "upstream.git")
	git(t, st, "init", "--quiet", "--bare", upstream)
	p := &gitPublisher{fakePublisher: &fakePublisher{}, upstream: upstream}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	src := source(t)
	task, _ := s.Add(store.Task{Source: src, Text: "Add w1.txt", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Done || got.PRNumber != 9 || p.pushed != 1 {
		t.Fatalf("the first round = %s, PR %d, %q; pushed %d", got.State, got.PRNumber, got.Error, p.pushed)
	}
	// main moves on meanwhile.
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "main moves on")
	return s, e, got, src, p
}

func TestARebasedBranchIsPushedAndItsPullRequestHasItsNewHead(t *testing.T) {
	s, e, task, src, p := rebasingTask(t)
	first := git(t, p.upstream, "rev-parse", p.branch)
	if err := s.Answer(task.ID, "Rebase it on main."); err != nil {
		t.Fatal(err)
	}
	again, _, _ := s.Claim()
	r, err := e.Run(context.Background(), again, nil)
	if err != nil {
		t.Fatalf("the round that rebased: %v", err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Done || got.Error != "" || p.pushed != 2 || len(p.edited) != 1 {
		t.Fatalf("after the rebase: %s, %q; pushed %d, edited %d", got.State, got.Error, p.pushed, len(p.edited))
	}
	head := git(t, r.Worktree.Dir, "rev-parse", "HEAD")
	if pr := git(t, p.upstream, "rev-parse", p.edited[0].Head); pr != head || pr == first {
		t.Errorf("the pull request's head is %s; the branch's is %s, and it was %s", pr, head, first)
	}
	main := git(t, src, "rev-parse", "main")
	if base := git(t, p.upstream, "merge-base", p.edited[0].Head, main); base != main {
		t.Errorf("the pushed branch is on %s, not on the new main %s", base, main)
	}
}

func TestABranchSomebodyMergedMainIntoIsPushedAndItsPullRequestUpdated(t *testing.T) {
	st := t.TempDir()
	upstream := filepath.Join(t.TempDir(), "upstream.git")
	// In its second round the agent takes the branch as it is on GitHub, where somebody merged main into it, and adds
	// a file on top.
	s, f := setup(t, `n=$(( $(cat "`+st+`/n" 2>/dev/null || echo 0) + 1 )); echo $n > "`+st+`/n"
if [ $n -ge 2 ]; then git fetch --quiet "`+upstream+`" "$(git branch --show-current)" && git merge --quiet --ff-only FETCH_HEAD; fi
echo $n > "w$n.txt"`)
	git(t, st, "init", "--quiet", "--bare", upstream)
	p := &gitPublisher{fakePublisher: &fakePublisher{}, upstream: upstream}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	src := source(t)
	task, _ := s.Add(store.Task{Source: src, Text: "Add w1.txt", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "main moves on")
	other := filepath.Join(t.TempDir(), "other")
	git(t, filepath.Dir(other), "clone", "--quiet", "--branch", p.branch, upstream, other)
	git(t, other, "fetch", "--quiet", src, "main")
	git(t, other, "merge", "--quiet", "--no-edit", "FETCH_HEAD")
	git(t, other, "push", "--quiet", "origin", p.branch)
	merged := git(t, other, "rev-parse", "HEAD")

	s.Answer(task.ID, "Add w2.txt.")
	again, _, _ := s.Claim()
	r, err := e.Run(context.Background(), again, nil)
	if err != nil {
		t.Fatalf("the round on top of the merge: %v", err)
	}
	got, _ := s.Get(task.ID)
	if rr := report(t, got); got.State != store.Done || got.Error != "" || rr.NeedsHuman || rr.Unpushed != nil || p.pushed != 2 {
		t.Fatalf("after the round: %s, %q; report needs a person %v, %q; pushed %d", got.State, got.Error, rr.NeedsHuman, rr.Why, p.pushed)
	}
	head := git(t, r.Worktree.Dir, "rev-parse", "HEAD")
	if pushed := git(t, upstream, "rev-parse", p.branch); pushed != head {
		t.Errorf("the upstream's branch is at %s, not at the branch's %s", pushed, head)
	}
	if base := git(t, upstream, "merge-base", p.branch, merged); base != merged {
		t.Errorf("the pushed branch lost the merge %s", merged)
	}
	if len(p.edited) != 1 || strings.Contains(p.edited[0].Title, "needs human") || !strings.Contains(p.edited[0].Body, "in 2 rounds") ||
		strings.Contains(p.edited[0].Body, "stale info") || p.body != p.edited[0].Body {
		t.Errorf("the pull request after the round: %+v", p.edited)
	}
}

func TestATaskWhoseBranchIsNotPushedNeedsAPerson(t *testing.T) {
	t.Run("its pull request's update", func(t *testing.T) {
		s, e, task, _, p := rebasingTask(t)
		before := git(t, p.upstream, "rev-parse", p.branch)
		// Somebody else pushes to the branch: the lease on what kamar pushed last refuses the rebased one.
		other := filepath.Join(t.TempDir(), "other")
		git(t, filepath.Dir(other), "clone", "--quiet", "--branch", p.branch, p.upstream, other)
		git(t, other, "commit", "--quiet", "--allow-empty", "-m", "somebody else's")
		git(t, other, "push", "--quiet", "origin", p.branch)
		s.Answer(task.ID, "Rebase it on main.")
		again, _, _ := s.Claim()
		lacks := "there has commits the branch lacks: " + git(t, other, "rev-parse", "--short", "HEAD") + " somebody else's"
		if _, err := e.Run(context.Background(), again, nil); err == nil || !strings.Contains(err.Error(), lacks) {
			t.Fatalf("Run = %v", err)
		}
		got, _ := s.Get(task.ID)
		r := report(t, got)
		if got.State != store.NeedsHuman || !r.NeedsHuman ||
			!strings.HasPrefix(got.Error, "updating its pull request: pushing "+p.branch+": ") || !strings.Contains(got.Error, lacks) ||
			r.Why != got.Error || len(p.edited) != 0 {
			t.Errorf("a task whose branch was not pushed = %s, %q; report needs a person %v, %q; edited %d",
				got.State, got.Error, r.NeedsHuman, r.Why, len(p.edited))
		}
		if now := git(t, p.upstream, "rev-parse", p.branch); now == before {
			t.Error("somebody else's push was taken away")
		}
	})
	t.Run("its first push", func(t *testing.T) {
		s, f := setup(t, "echo hi > done.txt")
		p := &gitPublisher{fakePublisher: &fakePublisher{}, refuse: errors.New("! [remote rejected] (protected branch)")}
		e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
		task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
		s.Start(task.ID)
		if _, err := e.Run(context.Background(), task, nil); err == nil {
			t.Fatal("Run = nil")
		}
		got, _ := s.Get(task.ID)
		r := report(t, got)
		if got.State != store.NeedsHuman || got.PRURL != "" || p.opened != 0 || !r.NeedsHuman || r.Why != got.Error ||
			!strings.HasPrefix(got.Error, "publishing: pushing kamar/"+task.ID+": ") || !strings.Contains(got.Error, "protected branch") {
			t.Errorf("a task whose branch was not pushed = %s, %q; report needs a person %v, %q; opened %d",
				got.State, got.Error, r.NeedsHuman, r.Why, p.opened)
		}
	})
}

func TestATaskWhosePullRequestIsNotOpenedStaysDone(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	p := &fakePublisher{fail: true}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	s.Start(task.ID)
	e.Run(context.Background(), task, nil)
	got, _ := s.Get(task.ID)
	if r := report(t, got); got.State != store.Done || r.NeedsHuman || r.Why != "" {
		t.Errorf("a task whose branch was pushed but its pull request not opened = %s, %q; report %v, %q", got.State, got.Error, r.NeedsHuman, r.Why)
	}
}

func report(t *testing.T, task store.Task) factory.Report {
	t.Helper()
	var r factory.Report
	if err := json.Unmarshal(task.Report, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPublishingATaskWhosePushFailedAgainLeavesItAsItWas(t *testing.T) {
	t.Run("its first push", func(t *testing.T) {
		s, f := setup(t, "echo hi > done.txt")
		upstream := filepath.Join(t.TempDir(), "upstream.git")
		git(t, filepath.Dir(upstream), "init", "--quiet", "--bare", upstream)
		p := &gitPublisher{fakePublisher: &fakePublisher{}, upstream: upstream, refuse: errors.New("! [remote rejected] (protected branch)")}
		e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
		task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
		s.Start(task.ID)
		e.Run(context.Background(), task, nil)
		got, _ := s.Get(task.ID)
		if got.State != store.NeedsHuman {
			t.Fatalf("after the failed push: %s, %q", got.State, got.Error)
		}
		p.refuse = nil
		pr, err := e.Publish(context.Background(), got)
		if err != nil || pr.Number != 9 {
			t.Fatalf("Publish = %+v, %v", pr, err)
		}
		got, _ = s.Get(task.ID)
		r := report(t, got)
		if got.State != store.Done || got.Error != "" || r.NeedsHuman || r.Why != "" || r.Unpushed != nil || p.pushed != 1 {
			t.Errorf("once pushed: %s, %q; report needs a person %v, %q, %+v; pushed %d", got.State, got.Error, r.NeedsHuman, r.Why, r.Unpushed, p.pushed)
		}
		if strings.Contains(p.body, "protected branch") || strings.Contains(p.body, "Needs a human") {
			t.Errorf("the pull request still says the push failed:\n%s", p.body)
		}
	})
	t.Run("its pull request's update", func(t *testing.T) {
		s, e, task, _, p := rebasingTask(t)
		p.refuse = errors.New("! [remote rejected] (protected branch)")
		s.Answer(task.ID, "Rebase it on main.")
		again, _, _ := s.Claim()
		r, _ := e.Run(context.Background(), again, nil)
		got, _ := s.Get(task.ID)
		if got.State != store.NeedsHuman || len(p.edited) != 0 {
			t.Fatalf("after the failed push: %s, %q; edited %d", got.State, got.Error, len(p.edited))
		}
		p.refuse = nil
		if pr, err := e.Publish(context.Background(), got); err != nil || pr.Number != 9 {
			t.Fatalf("Publish = %+v, %v", pr, err)
		}
		got, _ = s.Get(task.ID)
		if rr := report(t, got); got.State != store.Done || got.Error != "" || rr.NeedsHuman || rr.Unpushed != nil {
			t.Errorf("once pushed: %s, %q; report needs a person %v, %+v", got.State, got.Error, rr.NeedsHuman, rr.Unpushed)
		}
		if len(p.edited) != 1 || strings.Contains(p.edited[0].Title, "needs human") || strings.Contains(p.edited[0].Body, "protected branch") {
			t.Errorf("the pull request once pushed: %+v", p.edited)
		}
		if head := git(t, p.upstream, "rev-parse", p.branch); head != git(t, r.Worktree.Dir, "rev-parse", "HEAD") {
			t.Errorf("the pull request's head is %s, not the rebased branch's", head)
		}
	})
	t.Run("a task that needed a person before", func(t *testing.T) {
		r := factory.Report{NeedsHuman: true, Why: "the reviewer changed files"}
		r.MarkUnpushed("publishing: pushing x: refused")
		r.MarkUnpushed("publishing: pushing x: refused again")
		if !r.NeedsHuman || r.Why != "the reviewer changed files; publishing: pushing x: refused again" {
			t.Errorf("marked twice: %v, %q", r.NeedsHuman, r.Why)
		}
		if !r.Pushed() || !r.NeedsHuman || r.Why != "the reviewer changed files" || r.Pushed() {
			t.Errorf("once pushed: %v, %q", r.NeedsHuman, r.Why)
		}
	})
}
