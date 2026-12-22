package watch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// commitAt commits the files, by name and content, onto the branch checked out in dir as if at at.
func commitAt(t *testing.T, dir string, at time.Time, message string, files map[string]string) string {
	t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", "-A")
	cmd := exec.Command("git", "-C", dir, "commit", "--quiet", "-m", message)
	stamp := at.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	return git(t, dir, "rev-parse", "HEAD")
}

func subjects(cs []store.LaterCommit) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Subject)
	}
	return out
}

func TestWhatMendsAMergedPullRequestIsCountedAt14And30Days(t *testing.T) {
	w := newUndoWorld(t)
	p, err := w.store.GetPull("acme/api", 7)
	if err != nil || p.Pull.Merged == nil {
		t.Fatalf("#7 = %+v, %v", p, err)
	}
	merged := *p.Pull.Merged
	day := func(n int) time.Time { return merged.AddDate(0, 0, n) }
	// #7 wrote the only line of retry.go; README.md was there before it.
	commitAt(t, w.src, day(1), "fix(docs): say how it retries", map[string]string{"README.md": "Retries.\n"})
	commitAt(t, w.src, day(2), "feat: log above the retries", map[string]string{"retry.go": "log\nretry.go\n"})
	commitAt(t, w.src, day(3), "fix: say log in full", map[string]string{"retry.go": "logging\nretry.go\n"})
	git(t, w.src, "mv", "retry.go", "again.go")
	commitAt(t, w.src, day(4), "refactor: rename the retries", nil)
	commitAt(t, w.src, day(5), "fix(retry): wait between tries (#9)", map[string]string{"again.go": "logging\nretry, waiting\n"})
	revert := commitAt(t, w.src, day(20), "Revert \"Pull 7\" (#10)", map[string]string{"again.go": "logging\n"})
	commitAt(t, w.src, day(40), "Revert \"Pull 7\" (#11)", map[string]string{"again.go": "gone\n"})

	ctx := context.Background()
	at := func(days int) []store.AfterMerge {
		t.Helper()
		w.watcher.now = func() time.Time { return day(days) }
		if _, err := w.watcher.AfterMerge(ctx); err != nil {
			t.Fatal(err)
		}
		all, err := w.store.AfterMerges()
		if err != nil {
			t.Fatal(err)
		}
		return all[w.taskID]
	}
	if got := at(13); got != nil {
		t.Errorf("before 14 days it counted %+v", got)
	}
	got := at(15)
	if len(got) != 1 || got[0].Days != 14 || got[0].Pull != "acme/api#7" || len(got[0].Reverts) != 0 {
		t.Fatalf("at 15 days = %+v", got)
	}
	if s := subjects(got[0].Fixes); len(s) != 1 || s[0] != "fix(retry): wait between tries (#9)" {
		t.Errorf("the fixes of lines of #7 in 14 days = %q", s)
	}
	got = at(45)
	if len(got) != 2 || got[1].Days != 30 || len(got[0].Reverts) != 0 || len(got[1].Fixes) != 1 {
		t.Fatalf("at 45 days = %+v", got)
	}
	if len(got[1].Reverts) != 1 || got[1].Reverts[0].SHA != revert {
		t.Errorf("the reverts of #7 in 30 days = %+v", got[1].Reverts)
	}
	t.Logf("at 45 days: %+v", got)
}

func TestAFixMergedWithAMergeCommitCountsOnceByItsTitle(t *testing.T) {
	w := newUndoWorld(t)
	p, _ := w.store.GetPull("acme/api", 7)
	day := func(n int) time.Time { return p.Pull.Merged.AddDate(0, 0, n) }
	git(t, w.src, "switch", "--quiet", "-c", "nine")
	commitAt(t, w.src, day(1), "wip", map[string]string{"retry.go": "one\n"})
	commitAt(t, w.src, day(1), "fix: more", map[string]string{"retry.go": "two\n"})
	git(t, w.src, "switch", "--quiet", "main")
	git(t, w.src, "merge", "--quiet", "--no-ff", "--no-commit", "nine")
	commitAt(t, w.src, day(2), "Merge pull request #9 from acme/nine\n\nFix the retries", nil)

	w.watcher.now = func() time.Time { return day(14) }
	if _, err := w.watcher.AfterMerge(context.Background()); err != nil {
		t.Fatal(err)
	}
	all, _ := w.store.AfterMerges()
	got := all[w.taskID]
	if len(got) != 1 || len(got[0].Fixes) != 1 || got[0].Fixes[0].Subject != "Fix the retries" {
		t.Errorf("what mended #7 = %+v", got)
	}
}

func TestAFixKamarMarkedAsNeedingAPersonCounts(t *testing.T) {
	for _, message := range []string{"[needs human] fix(retry): wait between tries (#9)", "Merge pull request #9 from acme/nine\n\n[needs human] fix(retry): wait between tries (#9)"} {
		w := newUndoWorld(t)
		p, _ := w.store.GetPull("acme/api", 7)
		commitAt(t, w.src, p.Pull.Merged.AddDate(0, 0, 2), message, map[string]string{"retry.go": "waiting\n"})
		w.watcher.now = func() time.Time { return p.Pull.Merged.AddDate(0, 0, 14) }
		if _, err := w.watcher.AfterMerge(context.Background()); err != nil {
			t.Fatal(err)
		}
		all, _ := w.store.AfterMerges()
		if got := all[w.taskID]; len(got) != 1 || len(got[0].Fixes) != 1 || got[0].Fixes[0].Subject != "fix(retry): wait between tries (#9)" {
			t.Errorf("%q: what mended #7 = %+v", message, got)
		}
	}
}

func TestAPullRequestWhoseBaseIsGoneIsNotMeasuredNorTriedAgain(t *testing.T) {
	w := newUndoWorld(t)
	p, _ := w.store.GetPull("acme/api", 7)
	count := func(days int) []store.AfterMerge {
		t.Helper()
		w.watcher.now = func() time.Time { return p.Pull.Merged.AddDate(0, 0, days) }
		if more, err := w.watcher.AfterMerge(context.Background()); err != nil || more {
			t.Fatalf("at %d days: more %v, %v", days, more, err)
		}
		all, err := w.store.AfterMerges()
		if err != nil {
			t.Fatal(err)
		}
		return all[w.taskID]
	}
	if got := count(14); len(got) != 1 || got[0].Unmeasured {
		t.Fatalf("while its base is there = %+v", got)
	}
	p.Pull.Base = "stacked"
	if err := w.store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	if got := count(30); len(got) != 2 || got[0].Unmeasured || !got[1].Unmeasured || got[1].Days != 30 {
		t.Errorf("once its base is gone = %+v", got)
	}

	if err := w.store.SetAfterMerge(w.taskID, nil); err != nil {
		t.Fatal(err)
	}
	if got := count(14); len(got) != len(AfterDays) || !got[0].Unmeasured || !got[1].Unmeasured {
		t.Errorf("never measured, its base gone = %+v", got)
	}
	// All its days are settled: it is not looked at again, even with nowhere to read it from.
	if err := os.RemoveAll(w.src); err != nil {
		t.Fatal(err)
	}
	count(45)
}
