package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// riskyWorld is one whose briefer always finds a risk and something to look at, whatever it is asked.
func riskyWorld(t *testing.T) *safeWorld {
	t.Helper()
	w := newSafeWorld(t, config.AutoMergeOff)
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
cat > "`+w.prompts+`/$(git rev-parse HEAD)"
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"b","num_turns":2,"structured_output":{"summary":"It does a thing.","why":"Because.","changes":[],"decisions":[],"risks":[{"level":"high","area":"","what":"It may loop.","before":0}],"check":["the loop"],"beyond":"","mixed":"","since":"","gone":[]}}'
`)
	w.watcher.Factory.Runner = agent.Runner{Binary: bin}
	return w
}

// briefed is the brief a pull request has after a pass of kamar, and whether it asked for its risks.
func (w *safeWorld) briefed(t *testing.T, number int) (factory.Brief, bool) {
	t.Helper()
	if err := w.watcher.SettleBriefs(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.watcher.BriefNext(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	p, err := w.store.GetPull("acme/api", number)
	if err != nil {
		t.Fatal(err)
	}
	var b factory.Brief
	if err := json.Unmarshal(p.Brief, &b); err != nil || !b.Good() {
		t.Fatalf("the brief of #%d is %s, %v", number, p.Brief, err)
	}
	prompt, _ := os.ReadFile(filepath.Join(w.prompts, p.Pull.HeadSHA))
	return b, strings.Contains(string(prompt), "- risks:")
}

func (w *safeWorld) unbriefed(t *testing.T) {
	t.Helper()
	if err := w.store.SetBrief("acme/api", 7, "", json.RawMessage("")); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyWhatNoReviewerOfKamarApprovedIsBriefedWithItsRisks(t *testing.T) {
	review := func(v *factory.Review) func(*factory.Report) {
		return func(r *factory.Report) { r.Rounds[0].Review = v }
	}
	for _, c := range []struct {
		name  string
		pull  int
		risks bool
		do    func(*testing.T, *safeWorld)
	}{
		{"a task's, approved", 7, false, func(*testing.T, *safeWorld) {}},
		{"a task's, approved at that commit by name", 7, false, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, review(&factory.Review{Summary: "Fine.", Head: w.head7}))
		}},
		{"a task's, approved at another commit", 7, true, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, review(&factory.Review{Summary: "Fine.", Head: w.head8}))
		}},
		{"a task's, not approved", 7, true, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.NeedsHuman, review(&factory.Review{Summary: "It loops.", Head: w.head7, Findings: []factory.Finding{{Severity: "major", Problem: "It loops."}}}))
		}},
		{"a task's, whose reviewer failed", 7, true, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.NeedsHuman, review(&factory.Review{Head: w.head7}))
		}},
		{"a task's with no reviewer", 7, true, func(t *testing.T, w *safeWorld) { w.finish(t, store.Done, review(nil)) }},
		{"a task's, with somebody else's commit after", 7, true, func(t *testing.T, w *safeWorld) { w.newCommit(t) }},
		{"somebody else's", 8, true, func(*testing.T, *safeWorld) {}},
		{"dependabot's", 8, true, func(t *testing.T, w *safeWorld) {
			p, err := w.store.GetPull("acme/api", 8)
			if err != nil {
				t.Fatal(err)
			}
			p.Pull.Author = "dependabot[bot]"
			if err := w.store.SavePull(p); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := riskyWorld(t)
			w.unbriefed(t)
			c.do(t, w)
			b, asked := w.briefed(t, c.pull)
			if found := len(b.Risks) == 1 && len(b.Check) == 1; asked != c.risks || found != c.risks || b.Approved() == c.risks {
				t.Errorf("asked for its risks %v, brief = %+v", asked, b)
			}
		})
	}
}

func TestABriefLosesItsRisksOnceItsCommitIsApproved(t *testing.T) {
	w := riskyWorld(t)
	w.unbriefed(t)
	blocked := &factory.Review{Summary: "It loops.", Head: w.head7, Findings: []factory.Finding{{Severity: "major", Problem: "It loops."}}}
	w.finish(t, store.NeedsHuman, func(r *factory.Report) { r.Rounds[0].Review = blocked })
	if b, _ := w.briefed(t, 7); len(b.Risks) != 1 {
		t.Fatalf("before, brief = %+v", b)
	}
	// Its reviewer reads the same commit again, and approves it.
	w.finish(t, store.Done, func(r *factory.Report) {
		r.Rounds[0].Review = blocked
		r.Rounds = append(r.Rounds, factory.Round{Number: 2, Told: "It does not loop.", Review: &factory.Review{Summary: "Right.", Head: w.head7}})
	})
	if b, _ := w.briefed(t, 7); !b.Approved() || len(b.Risks) != 0 || len(b.Check) != 0 || b.Summary == "" {
		t.Errorf("once approved, brief = %+v", b)
	}
}

func TestABriefIsWrittenAgainWithItsRisksOnceItsCommitIsNoLongerApproved(t *testing.T) {
	fine := func(w *safeWorld) *factory.Review { return &factory.Review{Summary: "Fine.", Head: w.head7} }
	// again has the reviewer read the commit it approved once more.
	again := func(t *testing.T, w *safeWorld, state store.State, reviews ...*factory.Review) {
		w.finish(t, state, func(r *factory.Report) {
			r.Rounds[0].Review = fine(w)
			for i, v := range reviews {
				r.Rounds = append(r.Rounds, factory.Round{Number: i + 2, Told: "Kamar: the CI of your pull request #7 failed on commit abc", Review: v})
			}
		})
	}
	world := func(t *testing.T) (*safeWorld, *factory.Review) {
		w := riskyWorld(t)
		w.unbriefed(t)
		again(t, w, store.Done)
		if b, _ := w.briefed(t, 7); !b.Approved() || len(b.Risks) != 0 {
			t.Fatalf("approved, brief = %+v", b)
		}
		blocked := &factory.Review{Summary: "It loops.", Head: w.head7, Findings: []factory.Finding{{Severity: "major", Problem: "It loops."}}}
		again(t, w, store.NeedsHuman, blocked)
		return w, blocked
	}
	settled := func(t *testing.T, w *safeWorld) store.Pull {
		if err := w.watcher.SettleBriefs(); err != nil {
			t.Fatal(err)
		}
		p, err := w.store.GetPull("acme/api", 7)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	quiet := func(t *testing.T, w *safeWorld) {
		if err := w.watcher.SettleBriefs(); err != nil {
			t.Fatal(err)
		}
		if n, err := w.watcher.BriefNext(context.Background(), 10); err != nil || n != 0 {
			t.Errorf("the next pass briefed %d more, %v", n, err)
		}
	}

	t.Run("written again", func(t *testing.T) {
		w, _ := world(t)
		if p := settled(t, w); !p.Stale() {
			t.Errorf("until then, its brief passes for one of its commit as it is now: %s", p.Brief)
		}
		b, asked := w.briefed(t, 7)
		if !asked || b.Approved() || len(b.Risks) != 1 || b.Risks[0].New || len(b.Check) != 1 || b.Before != "" {
			t.Errorf("asked for its risks %v, brief = %+v", asked, b)
		}
		quiet(t, w)
	})
	t.Run("only once its task stops", func(t *testing.T) {
		w, _ := world(t)
		task, err := w.store.Get(w.taskID)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.store.Answer(w.taskID, "Look again."); err != nil {
			t.Fatal(err)
		}
		quiet(t, w)
		// The reviewer asked for changes on the same commit, and the next round is at them.
		if err := errors.Join(w.store.Start(w.taskID), w.store.Progress(w.taskID, task.Report)); err != nil {
			t.Fatal(err)
		}
		quiet(t, w)
		if p := settled(t, w); p.Stale() {
			t.Errorf("while its task goes on, its brief is to be written again: %s", p.Brief)
		}
		if err := w.store.Finish(w.taskID, store.NeedsHuman, task.Report, ""); err != nil {
			t.Fatal(err)
		}
		if b, asked := w.briefed(t, 7); !asked || b.Approved() || len(b.Risks) != 1 {
			t.Errorf("once it stopped, asked for its risks %v, brief = %+v", asked, b)
		}
	})
	t.Run("the briefer fails", func(t *testing.T) {
		w, _ := world(t)
		w.watcher.Factory.Runner = agent.Runner{Binary: filepath.Join(t.TempDir(), "none")}
		if b, _ := w.briefed(t, 7); b.Error == "" || b.Summary == "" {
			t.Errorf("brief = %+v", b)
		}
		quiet(t, w)
	})
	t.Run("its task is removed", func(t *testing.T) {
		w := riskyWorld(t)
		w.unbriefed(t)
		again(t, w, store.Done)
		w.briefed(t, 7)
		if err := w.store.Delete(w.taskID); err != nil {
			t.Fatal(err)
		}
		if p := settled(t, w); p.Stale() {
			t.Errorf("with nobody taking the approval back, its brief is to be written again: %s", p.Brief)
		}
	})
	t.Run("approved once more before", func(t *testing.T) {
		w, blocked := world(t)
		settled(t, w)
		again(t, w, store.Done, blocked, fine(w))
		if p := settled(t, w); p.Stale() {
			t.Errorf("its brief still waits to be written again: %s", p.Brief)
		}
	})
}

func TestAPullRequestOpenFromBeforeKeepsItsRisksUntilItsBriefIsWrittenAgain(t *testing.T) {
	w := riskyWorld(t)
	w.brief(t, w.head7, factory.Brief{Summary: "Retries the webhooks.", Risks: []factory.BriefRisk{{Level: "high", What: "It may retry forever."}}, Check: []string{"the loop"}})
	if b, _ := w.briefed(t, 7); len(b.Risks) != 1 || len(b.Check) != 1 {
		t.Errorf("brief = %+v", b)
	}
	was := w.head7
	w.newCommit(t)
	w.finish(t, store.Done, func(*factory.Report) {})
	b, _ := w.briefed(t, 7)
	if b.SHA != w.head7 || b.Before != was || len(b.Risks) != 0 || len(b.Check) != 0 || len(b.Resolved) != 0 {
		t.Errorf("written again, brief = %+v", b)
	}
}

// The notes of a release are told which pull requests kamar's reviewer approved, and keep what the others warn of.
func TestTheNotesOfAReleaseKnowWhichOfItsPullRequestsAreApproved(t *testing.T) {
	w := riskyWorld(t)
	pulls := func() (seven, eight factory.ReleasePull) {
		in := ReleaseInput(context.Background(), w.store, "", "", store.Release{Repo: "acme/api", Name: "v2", Pulls: []int{7, 8}}, "v1")
		return in.Pulls[0], in.Pulls[1]
	}
	// The brief of #7 is of before, with the risk it found.
	if seven, eight := pulls(); seven.Approved || len(seven.Risks) != 1 || eight.Approved {
		t.Errorf("with a brief of before, #7 = %+v, #8 = %+v", seven, eight)
	}
	w.unbriefed(t)
	if seven, eight := pulls(); !seven.Approved || eight.Approved {
		t.Errorf("with no brief, #7 = %+v, #8 = %+v", seven, eight)
	}
	w.briefed(t, 7)
	if seven, eight := pulls(); !seven.Approved || len(seven.Risks) != 0 || eight.Approved || len(eight.Risks) != 1 {
		t.Errorf("once briefed, #7 = %+v, #8 = %+v", seven, eight)
	}
	removed := riskyWorld(t)
	removed.unbriefed(t)
	removed.briefed(t, 7)
	if err := removed.store.Delete(removed.taskID); err != nil {
		t.Fatal(err)
	}
	stillApproved := func(when string) {
		t.Helper()
		in := ReleaseInput(context.Background(), removed.store, "", "", store.Release{Repo: "acme/api", Name: "v2", Pulls: []int{7}}, "v1")
		if seven := in.Pulls[0]; !seven.Approved || len(seven.Risks) != 0 {
			t.Errorf("with its task removed, %s, #7 = %+v", when, seven)
		}
	}
	stillApproved("before the next sync")
	// The next sync finds no task for it.
	for _, merged := range []bool{false, true} {
		removed.closed7 = merged
		if err := removed.watcher.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		if p, err := removed.store.GetPull("acme/api", 7); err != nil || p.TaskID != "" || (p.Pull.Merged != nil) != merged {
			t.Fatalf("once synced, #7 = %+v, %v", p, err)
		}
		stillApproved(fmt.Sprintf("synced, merged %v", merged))
	}
	w.finish(t, store.NeedsHuman, func(r *factory.Report) {
		r.Rounds[0].Review = &factory.Review{Summary: "It loops.", Findings: []factory.Finding{{Severity: "major", Problem: "It loops."}}}
	})
	w.unbriefed(t)
	if seven, _ := pulls(); seven.Approved {
		t.Errorf("not approved, #7 = %+v", seven)
	}
}
