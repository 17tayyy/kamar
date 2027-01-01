package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func init() { network.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond} }

// safeWorld is a world whose #7, the task's, meets every condition to be merged on its own: its task ended done,
// approved with nothing left, its evidence map complete and its gates passed at the commit the pull request is at, a
// green check on that commit, a small change outside the protected paths, and a brief of that commit with no new risk.
type safeWorld struct {
	*world
	merged []string
	said   []string
	// checks are the check runs GitHub has on #7's head, files its files, and state how mergeable it is.
	checks string
	files  string
	state  string
}

func newSafeWorld(t *testing.T, mode string) *safeWorld {
	t.Helper()
	w := &safeWorld{world: newWorld(t), state: "clean",
		checks: `[{"id":1,"name":"test","status":"completed","conclusion":"success"}]`,
		files:  `[{"filename":"retry.go","status":"added","additions":120},{"filename":"webhooks.go","status":"modified","additions":30,"deletions":10}]`}
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits/"+w.head7+"/check-runs") && w.checks == "error":
			http.Error(rw, "GitHub is having a bad day", http.StatusBadGateway)
		case strings.HasSuffix(r.URL.Path, "/commits/"+w.head7+"/check-runs"):
			fmt.Fprintf(rw, `{"check_runs":%s}`, w.checks)
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			rw.Write([]byte(`{"check_runs":[]}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		case strings.HasSuffix(r.URL.Path, "/pulls/7/files"):
			rw.Write([]byte(w.files))
		case r.URL.Path == "/repos/acme/api/pulls/7" && r.Method == http.MethodGet:
			fmt.Fprintf(rw, `{"state":"open","draft":false,"merged":false,"mergeable":true,"mergeable_state":%q,"head":{"sha":%q}}`, w.state, w.head7)
		case r.URL.Path == "/repos/acme/api/pulls/8" && r.Method == http.MethodGet:
			fmt.Fprintf(rw, `{"state":"open","draft":false,"merged":false,"mergeable":true,"mergeable_state":"blocked","head":{"sha":%q}}`, w.head8)
		case r.URL.Path == "/repos/acme/api/pulls/7/merge" && r.Method == http.MethodPut:
			var in map[string]string
			json.NewDecoder(r.Body).Decode(&in)
			w.merged = append(w.merged, in["merge_method"]+" "+in["sha"])
			rw.Write([]byte(`{"merged":true}`))
		default:
			return false
		}
		return true
	}
	w.watcher.Say = func(s string) { w.said = append(w.said, s) }
	w.setMode(mode)
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.finish(t, store.Done, func(*factory.Report) {})
	w.brief(t, w.head7, factory.Brief{Summary: "Retries the webhooks.", Risks: []factory.BriefRisk{{Level: "low", What: "more calls"}}})
	return w
}

func (w *safeWorld) setMode(mode string) {
	w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, AutoMerge: mode}}})
}

// finish ends the task in state with a report that meets every condition, changed by change.
func (w *safeWorld) finish(t *testing.T, state store.State, change func(*factory.Report)) {
	t.Helper()
	test := gates.Gate{Name: "test", Command: "go test ./..."}
	// Without a worktree to go on in, a failing check does not have the task fix it, which would leave it queued.
	r := factory.Report{ID: w.taskID, Worktree: repo.Worktree{Branch: w.branch7, Base: "main"},
		Commits: []string{"feat: retry the webhooks"}, Log: []repo.Made{{SHA: w.head7, Subject: "feat: retry the webhooks"}},
		Rounds: []factory.Round{{Number: 1, Gates: []gates.Outcome{{Gate: test, OK: true}},
			Review:   &factory.Review{Summary: "Does what it says."},
			Proofs:   []factory.Proof{{Point: "a test retries", Files: []string{"go-test.txt"}}, {Point: "CI green", NotDone: "needs GitHub"}},
			Evidence: []factory.EvidenceFile{{Name: "go-test.txt", Size: 10}}}}}
	change(&r)
	data, _ := json.Marshal(r)
	if task, _ := w.store.Get(w.taskID); task.State != store.Queued {
		if err := w.store.Answer(w.taskID, "again"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.store.Start(w.taskID); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Finish(w.taskID, state, data, ""); err != nil {
		t.Fatal(err)
	}
}

func (w *safeWorld) brief(t *testing.T, sha string, b factory.Brief) {
	t.Helper()
	b.SHA = sha
	data, _ := json.Marshal(b)
	if err := w.store.SetBrief("acme/api", 7, sha, data); err != nil {
		t.Fatal(err)
	}
}

func (w *safeWorld) follow(t *testing.T) {
	t.Helper()
	if err := w.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (w *safeWorld) flags() (method, mark string) {
	method, _, _ = w.store.Flag(AutoMerge("acme/api", 7))
	mark, _, _ = w.store.Flag(ByKamar("acme/api", 7))
	return method, mark
}

func (w *safeWorld) verdict(t *testing.T) Verdict {
	t.Helper()
	p, err := w.store.GetPull("acme/api", 7)
	if err != nil {
		t.Fatal(err)
	}
	return Assess(w.store, w.watcher.Config.Get().Repos[0], p)
}

// newCommit pushes a commit to #7's branch after its review, as kamar's fix of its CI would.
func (w *safeWorld) newCommit(t *testing.T) {
	t.Helper()
	git(t, w.src, "switch", "--quiet", "b7")
	w.head7 = commit(t, w.src, "retry_fix.go")
	git(t, w.src, "update-ref", "refs/pull/7/head", w.head7)
	git(t, w.src, "switch", "--quiet", "main")
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestKamarMergesBySelfAPullRequestThatMeetsEveryCondition(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	if v := w.verdict(t); len(v.Missing) != 1 || v.Missing[0] != (Missing{Code: MissChecks, Detail: "unread"}) {
		t.Fatalf("before kamar read its checks, #7 misses %v", v.Missing)
	}
	w.state = "blocked"
	w.follow(t)
	if method, mark := w.flags(); method != "squash" || mark != w.head7 {
		t.Fatalf("kamar did not mark #7 to merge: %q %q", method, mark)
	}
	if v := w.verdict(t); !v.Ready || !v.Marked || len(v.Missing) != 0 {
		t.Errorf("verdict = %+v", v)
	}
	if len(w.merged) != 0 {
		t.Fatalf("#7 was merged while GitHub blocks it: %v", w.merged)
	}

	w.state = "clean"
	w.follow(t)
	if len(w.merged) != 1 || w.merged[0] != "squash "+w.head7 {
		t.Fatalf("merged = %v", w.merged)
	}
	if method, mark := w.flags(); method != "" || mark != "" {
		t.Errorf("after merging, the flags are %q %q", method, mark)
	}
	if !strings.Contains(strings.Join(w.said, "\n"), "merged acme/api#7 by itself: Pull 7") {
		t.Errorf("said %q", w.said)
	}
	if alone, _ := w.store.FlagsWith(MergedAlone); alone[w.taskID] != "acme/api#7" {
		t.Errorf("merged alone = %v", alone)
	}
}

// minorsRound turns a report into one approved with a minor finding in its first round and closed by its round at the
// minor findings, which, not tried again, gives no evidence map of its own.
func minorsRound(r *factory.Report) {
	first := r.Rounds[0]
	first.Review = &factory.Review{Summary: "Does what it says.", Findings: []factory.Finding{{File: "retry.go", Severity: "minor", Problem: "a typo"}}}
	r.Rounds = []factory.Round{first, {Number: 2, Minors: true, Gates: first.Gates, Review: &factory.Review{Summary: "The typo is fixed."}}}
}

func TestATaskApprovedWithMinorsMergesBySelfOnTheApprovedRoundsEvidence(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.finish(t, store.Done, minorsRound)
	w.follow(t)
	if len(w.merged) != 1 || w.merged[0] != "squash "+w.head7 {
		t.Fatalf("merged = %v, verdict = %+v", w.merged, w.verdict(t))
	}

	w = newSafeWorld(t, config.AutoMergeSafe)
	w.finish(t, store.Done, func(r *factory.Report) {
		minorsRound(r)
		r.Rounds[0].Proofs[0].Files = nil
	})
	w.follow(t)
	if v := w.verdict(t); len(w.merged) != 0 || v.Ready || len(v.Missing) != 1 || v.Missing[0] != (Missing{Code: MissProofs}) {
		t.Errorf("merged = %v, verdict = %+v, with the approved round's map lacking a proof", w.merged, v)
	}
}

// A pull request that came back once approved, with nothing that may run changed since, gives no evidence map of its own:
// the approved round's stands, also after a round at the minor findings.
func TestATaskThatCameBackMergesBySelfOnTheApprovedRoundsEvidence(t *testing.T) {
	for _, minors := range []bool{false, true} {
		w := newSafeWorld(t, config.AutoMergeSafe)
		w.finish(t, store.Done, func(r *factory.Report) {
			first := r.Rounds[0]
			r.Rounds = append(r.Rounds, factory.Round{Number: 2, Approved: "abc", Kept: 1, Gates: first.Gates, Review: &factory.Review{Summary: "Only a test changed.", Since: "abc"}})
			if minors {
				r.Rounds = append(r.Rounds, factory.Round{Number: 3, Minors: true, Gates: first.Gates, Review: &factory.Review{Summary: "The typo is fixed."}})
			}
		})
		w.follow(t)
		if len(w.merged) != 1 || w.merged[0] != "squash "+w.head7 {
			t.Errorf("minors %v: merged = %v, verdict = %+v", minors, w.merged, w.verdict(t))
		}
	}
}

// dropped is a finding the reviewer blocked on and a second reading of the code did not confirm.
var dropped = factory.Finding{File: "retry.go", Severity: "minor", Problem: "it retries for ever", Was: "blocker", Unconfirmed: "retry.go:9 stops at three"}

func TestAFindingASecondReadingDidNotConfirmDoesNotKeepKamarFromMerging(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.finish(t, store.Done, func(r *factory.Report) { r.Rounds[0].Review.Findings = []factory.Finding{dropped} })
	w.follow(t)
	if len(w.merged) != 1 || w.merged[0] != "squash "+w.head7 {
		t.Fatalf("merged = %v, verdict = %+v", w.merged, w.verdict(t))
	}

	w = newSafeWorld(t, config.AutoMergeSafe)
	w.finish(t, store.Done, func(r *factory.Report) {
		r.Rounds[0].Review.Findings = []factory.Finding{dropped, {File: "retry.go", Severity: "minor", Problem: "a typo"}}
	})
	w.follow(t)
	if v := w.verdict(t); len(w.merged) != 0 || len(v.Missing) != 1 || v.Missing[0] != (Missing{Code: MissReview}) {
		t.Errorf("merged = %v, verdict = %+v, with another finding open", w.merged, v)
	}
}

func TestTheBriefOfAPullRequestHearsWhatWasNotConfirmed(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.finish(t, store.Done, func(r *factory.Report) {
		r.Rounds[0].Review.Findings = []factory.Finding{{File: "retry.go", Severity: "minor", Problem: "a typo"}, dropped}
	})
	p, err := w.store.GetPull("acme/api", 7)
	if err != nil {
		t.Fatal(err)
	}
	if said := w.watcher.context(p); !strings.Contains(said, "- [minor] retry.go: a typo\n- [minor] retry.go: it retries for ever "+
		"(found as blocker; a second reading of the code did not confirm it, and nobody has to fix it: retry.go:9 stops at three)\n") {
		t.Errorf("the brief is asked with:\n%s", said)
	}
}

func TestEachConditionKeepsKamarFromMergingBySelf(t *testing.T) {
	for _, c := range []struct {
		name string
		want Missing
		do   func(*testing.T, *safeWorld)
	}{
		{"the task did not end done", Missing{Code: MissTask, Detail: "needs_human"}, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.NeedsHuman, func(*factory.Report) {})
		}},
		{"the reviewer left a finding", Missing{Code: MissReview}, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, func(r *factory.Report) {
				r.Rounds[0].Review.Findings = []factory.Finding{{File: "retry.go", Severity: "minor", Problem: "a typo"}}
			})
		}},
		{"the agent left a finding unfixed", Missing{Code: MissReview}, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, func(r *factory.Report) { r.Rounds[0].Left = []string{"the typo: on purpose"} })
		}},
		{"the evidence map lacks a proof", Missing{Code: MissProofs}, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, func(r *factory.Report) { r.Rounds[0].Proofs[0].Files = nil })
		}},
		{"a gate failed", Missing{Code: MissGates}, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, func(r *factory.Report) { r.Rounds[0].Gates[0].OK = false })
		}},
		{"the reviewer read another commit", Missing{Code: MissHead}, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, func(r *factory.Report) { r.Log[0].SHA = w.head8 })
		}},
		{"a check failed", Missing{Code: MissChecks, Detail: "failed"}, func(t *testing.T, w *safeWorld) {
			w.checks = `[{"id":1,"name":"test","status":"completed","conclusion":"success"},{"id":2,"name":"lint","status":"completed","conclusion":"failure"}]`
		}},
		{"a check still runs", Missing{Code: MissChecks, Detail: "pending"}, func(t *testing.T, w *safeWorld) {
			w.checks = `[{"id":1,"name":"test","status":"in_progress"}]`
		}},
		{"it touches the CI", Missing{Code: MissProtected, Detail: ".github/workflows/ci.yml"}, func(t *testing.T, w *safeWorld) {
			w.files = `[{"filename":"retry.go","status":"added","additions":10},{"filename":".github/workflows/ci.yml","status":"modified","additions":1}]`
			w.watcher.Sync(context.Background())
		}},
		{"it adds a migration its repository protects", Missing{Code: MissProtected, Detail: "internal/store/testdata/migrations.sha256"}, func(t *testing.T, w *safeWorld) {
			// The paths of one repository, such as the sums of its migrations, are its own to name in kamar.yaml.
			w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, AutoMerge: config.AutoMergeSafe,
				AutoMergeProtected: []string{".github/**", "internal/store/testdata/migrations.sha256"}}}})
			w.files = `[{"filename":"internal/store/testdata/migrations.sha256","status":"modified","additions":1}]`
			w.watcher.Sync(context.Background())
		}},
		{"it renames a deploy script away", Missing{Code: MissProtected, Detail: "scripts/deploy.sh"}, func(t *testing.T, w *safeWorld) {
			w.files = `[{"filename":"scripts/ship.sh","previous_filename":"scripts/deploy.sh","status":"renamed"}]`
			w.watcher.Sync(context.Background())
		}},
		{"it changes too many lines", Missing{Code: MissSize, Detail: "401/400"}, func(t *testing.T, w *safeWorld) {
			w.files = `[{"filename":"retry.go","status":"added","additions":300},{"filename":"webhooks.go","status":"modified","additions":50,"deletions":51}]`
			w.watcher.Sync(context.Background())
		}},
		{"it weakens a test", Missing{Code: MissTests, Detail: "skip added: retry_test.go: t.Skip(\"flaky\")"}, func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, func(r *factory.Report) {
				r.Weakened = &factory.Weakened{Skips: []string{`retry_test.go: t.Skip("flaky")`}}
			})
		}},
		{"its brief read another commit", Missing{Code: MissBrief, Detail: "stale"}, func(t *testing.T, w *safeWorld) {
			w.brief(t, w.head8, factory.Brief{Summary: "Retries the webhooks."})
		}},
		{"its brief failed on this commit", Missing{Code: MissBrief, Detail: "stale"}, func(t *testing.T, w *safeWorld) {
			w.brief(t, w.head7, factory.Brief{Summary: "Retries the webhooks.", Error: "the briefer stopped"})
		}},
		{"its brief marks a new risk", Missing{Code: MissBrief, Detail: "risks"}, func(t *testing.T, w *safeWorld) {
			w.brief(t, w.head7, factory.Brief{Summary: "Retries the webhooks.", Risks: []factory.BriefRisk{{Level: "medium", What: "loops", New: true}}})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newSafeWorld(t, config.AutoMergeSafe)
			c.do(t, w)
			w.follow(t)
			if len(w.merged) != 0 {
				t.Errorf("merged %v", w.merged)
			}
			if method, mark := w.flags(); method != "" || mark != "" {
				t.Errorf("flags = %q %q", method, mark)
			}
			if v := w.verdict(t); v.Ready || len(v.Missing) != 1 || v.Missing[0] != c.want {
				t.Errorf("verdict = %+v, want it to miss only %v", v, c.want)
			}
		})
	}
}

func TestAPullRequestWithoutChecksIsNotMergedBySelf(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.checks = `[]`
	w.follow(t)
	if method, _ := w.flags(); method != "" || len(w.merged) != 0 {
		t.Errorf("a pull request without checks: flag %q, merged %v", method, w.merged)
	}
	if v := w.verdict(t); len(v.Missing) != 1 || v.Missing[0] != (Missing{Code: MissChecks, Detail: "none"}) {
		t.Errorf("verdict = %+v", v)
	}
}

func TestANewCommitTakesOffKamarsMarkButNotTheUsers(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.state = "blocked"
	w.follow(t)
	if method, mark := w.flags(); method != "squash" || mark == "" {
		t.Fatalf("kamar did not mark #7: %q %q", method, mark)
	}
	w.newCommit(t)
	w.follow(t)
	if method, mark := w.flags(); method != "" || mark != "" {
		t.Errorf("after a commit nobody reviewed, kamar's mark stays: %q %q", method, mark)
	}
	if !strings.Contains(strings.Join(w.said, "\n"), "acme/api#7 no longer merges by itself: head") {
		t.Errorf("said %q", w.said)
	}

	u := newSafeWorld(t, config.AutoMergeSafe)
	u.state = "blocked"
	u.store.SetFlag(AutoMerge("acme/api", 7), "rebase")
	u.follow(t)
	u.newCommit(t)
	u.follow(t)
	if method, mark := u.flags(); method != "rebase" || mark != "" {
		t.Errorf("kamar touched the user's mark: %q %q", method, mark)
	}
}

func TestKamarNeverMarksAgainWhatTheUserTookOff(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.state = "blocked"
	w.follow(t)
	// What the API does when the user takes kamar's mark off.
	w.store.SetFlag(ByKamar("acme/api", 7), Declined)
	w.store.SetFlag(AutoMerge("acme/api", 7), "")
	w.state = "clean"
	w.follow(t)
	if method, _ := w.flags(); method != "" || len(w.merged) != 0 {
		t.Errorf("kamar marked again what the user took off: %q, merged %v", method, w.merged)
	}
	if v := w.verdict(t); !v.Declined || v.Marked {
		t.Errorf("verdict = %+v", v)
	}
}

func TestWithAutomergeOffKamarMarksNothingAndTakesOffItsOwn(t *testing.T) {
	for _, mode := range []string{"", config.AutoMergeOff} {
		w := newSafeWorld(t, mode)
		w.follow(t)
		if method, mark := w.flags(); method != "" || mark != "" || len(w.merged) != 0 {
			t.Errorf("automerge %q: flags %q %q, merged %v", mode, method, mark, w.merged)
		}
		if v := w.verdict(t); v.Ready || v.Mode != config.AutoMergeOff {
			t.Errorf("automerge %q: verdict = %+v", mode, v)
		}
	}

	w := newSafeWorld(t, config.AutoMergeSafe)
	w.state = "blocked"
	w.follow(t)
	w.store.SetFlag(AutoMerge("acme/api", 8), "merge")
	w.setMode(config.AutoMergeOff)
	w.follow(t)
	if method, mark := w.flags(); method != "" || mark != "" {
		t.Errorf("with automerge off, kamar's mark stays: %q %q", method, mark)
	}
	if m, _, _ := w.store.Flag(AutoMerge("acme/api", 8)); m != "merge" {
		t.Errorf("the user's mark on #8 went: %q", m)
	}

	// With ci_fix off too, kamar still looks at the pull requests it marked, to take its marks off.
	f := newSafeWorld(t, config.AutoMergeSafe)
	f.state = "blocked"
	f.follow(t)
	no := false
	f.watcher.Config = config.Fixed(config.Config{CIFix: &no, Repos: []config.Repo{{Source: f.src, AutoMerge: config.AutoMergeOff}}})
	f.follow(t)
	if method, mark := f.flags(); method != "" || mark != "" {
		t.Errorf("with ci_fix and automerge off, kamar's mark stays: %q %q", method, mark)
	}
}

func TestAutomergeSettingsOfARepository(t *testing.T) {
	for path, protected := range map[string]bool{"db/schema.sql": true, ".github/workflows/ci.yml": false, "dbx/a": false} {
		w := newSafeWorld(t, config.AutoMergeSafe)
		w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, AutoMerge: config.AutoMergeSafe,
			AutoMergeProtected: []string{"db/**"}, AutoMergeLines: 50}}})
		w.files = fmt.Sprintf(`[{"filename":%q,"status":"modified","additions":50}]`, path)
		w.watcher.Sync(context.Background())
		w.follow(t)
		v := w.verdict(t)
		if got := len(v.Missing) == 1 && v.Missing[0] == (Missing{Code: MissProtected, Detail: path}); got != protected {
			t.Errorf("%s: verdict = %+v", path, v)
		}
		if !protected && !v.Ready {
			t.Errorf("%s with 50 lines of 50: verdict = %+v", path, v)
		}
	}
}

func TestKamarKeepsItsMarkWhenItCannotReadTheChecks(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.state = "blocked"
	w.follow(t)
	good := w.checks
	w.checks = "error"
	if err := w.watcher.Follow(context.Background()); err == nil {
		t.Error("a failed read of the checks was not said")
	}
	if method, mark := w.flags(); method != "squash" || mark != w.head7 {
		t.Errorf("after a failed read of the checks, the flags are %q %q", method, mark)
	}
	if v := w.verdict(t); !v.Ready {
		t.Errorf("after a failed read of the checks, verdict = %+v", v)
	}
	w.checks = good
	w.follow(t)
	if said := strings.Join(w.said, "\n"); strings.Contains(said, "no longer merges") {
		t.Errorf("kamar took its mark off and put it back: %q", said)
	}
	w.checks = `[{"id":1,"name":"test","status":"completed","conclusion":"failure"}]`
	w.follow(t)
	if method, mark := w.flags(); method != "" || mark != "" {
		t.Errorf("after a red check, the flags are %q %q", method, mark)
	}
}

func TestWithoutReadingTheChecksKamarStillTakesItsMarkOff(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(*testing.T, *safeWorld)
	}{
		{"a new commit", func(t *testing.T, w *safeWorld) { w.newCommit(t) }},
		{"automerge off", func(t *testing.T, w *safeWorld) { w.setMode(config.AutoMergeOff) }},
		{"a new risk", func(t *testing.T, w *safeWorld) {
			w.brief(t, w.head7, factory.Brief{Summary: "Retries the webhooks.", Risks: []factory.BriefRisk{{Level: "high", What: "loops", New: true}}})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newSafeWorld(t, config.AutoMergeSafe)
			w.state = "blocked"
			w.follow(t)
			if method, _ := w.flags(); method != "squash" {
				t.Fatalf("kamar did not mark #7: %q", method)
			}
			w.checks = "error"
			c.do(t, w)
			w.watcher.Follow(context.Background())
			if method, mark := w.flags(); method != "" || mark != "" {
				t.Errorf("kamar's mark stays: %q %q", method, mark)
			}
		})
	}

	// Nor does it put a mark it cannot judge.
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.checks = "error"
	w.watcher.Follow(context.Background())
	if method, mark := w.flags(); method != "" || mark != "" {
		t.Errorf("kamar marked #7 without reading its checks: %q %q", method, mark)
	}
}

// One kamar marked that GitHub keeps out says why while it waits, and goes in on its own once GitHub lets it.
func TestWhatKamarMarkedSaysWhyGitHubKeepsItOut(t *testing.T) {
	w := newSafeWorld(t, config.AutoMergeSafe)
	w.state = "blocked"
	w.follow(t)
	want := w.head7 + " " + StayedBlocked
	if why, _, _ := w.store.Flag(Stayed("acme/api", 7)); why != want || len(w.merged) != 0 || w.watcher.markedAt("acme/api", 7) == "" {
		t.Errorf("it stays out as %q, not %q, and merged %v", why, want, w.merged)
	}
	w.state = "clean"
	w.follow(t)
	if why, _, _ := w.store.Flag(Stayed("acme/api", 7)); why != "" || len(w.merged) != 1 {
		t.Errorf("once GitHub lets it in it merged %v, and stayed out as %q", w.merged, why)
	}
}

// What a pull request lacked is what it lacked as kamar saw it merged, whoever merged it.
func TestWhatAMergedPullRequestLackedIsKeptOnce(t *testing.T) {
	for name, c := range map[string]struct {
		mode, code, detail string
		prepare            func(t *testing.T, w *safeWorld)
	}{
		"nothing": {mode: config.AutoMergeSafe},
		"off":     {mode: config.AutoMergeOff, code: store.MissOff},
		"its reviewer": {mode: config.AutoMergeSafe, code: MissReview, prepare: func(t *testing.T, w *safeWorld) {
			w.finish(t, store.Done, func(r *factory.Report) { r.Rounds[0].Review = nil })
		}},
		"too many lines": {mode: config.AutoMergeSafe, code: MissSize, detail: "5000/400", prepare: func(t *testing.T, w *safeWorld) {
			w.files = `[{"filename":"retry.go","status":"added","additions":5000}]`
		}},
		"a protected path": {mode: config.AutoMergeSafe, code: MissProtected, detail: ".github/workflows/ci.yml", prepare: func(t *testing.T, w *safeWorld) {
			w.files = `[{"filename":".github/workflows/ci.yml","status":"modified","additions":1}]`
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSafeWorld(t, c.mode)
			if c.prepare != nil {
				c.prepare(t, w)
			}
			w.state = "blocked"
			w.follow(t)
			if err := w.watcher.Store.SetFlag(ChecksRead("acme/api", 7), `{"sha":"`+w.head7+`","total":1,"passed":1}`); err != nil {
				t.Fatal(err)
			}
			if _, kept, _ := w.store.MergeMissOf("acme/api", 7); kept {
				t.Fatal("what an open one lacks is kept")
			}
			w.closed7 = true
			sync := func() store.MergeMiss {
				t.Helper()
				if err := w.watcher.Sync(context.Background()); err != nil {
					t.Fatal(err)
				}
				m, kept, err := w.store.MergeMissOf("acme/api", 7)
				if err != nil || !kept {
					t.Fatalf("what it lacked was not kept: %v", err)
				}
				return m
			}
			got := sync()
			if got.Code != c.code || got.Detail != c.detail || got.Task != w.taskID || got.At.IsZero() {
				t.Errorf("it lacked %+v, not %s %s", got, c.code, c.detail)
			}
			// What changes later is not what it lacked then.
			w.setMode(config.AutoMergeOff)
			if again := sync(); again != got {
				t.Errorf("it is %+v once its repository merges nothing on its own", again)
			}
		})
	}
}

func TestWhatMergedBeforeKamarLookedIsNotMeasured(t *testing.T) {
	w := newWorld(t)
	w.closed7 = true
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m, kept, _ := w.store.MergeMissOf("acme/api", 7); kept {
		t.Errorf("one merged before the first look lacked %+v", m)
	}
}

// A pull request that came back once approved waits for a person when its reviewer accepted something new, and only then.
// What its report has is what any computer of the user sends, with this kamar or an older one: what each review accepted.
func TestAPullRequestThatChangedOnceApprovedWaitsWhenItsReviewerAcceptsSomethingNew(t *testing.T) {
	old := factory.Settled{What: "It was not timed.", Why: "It is short."}
	fresh := factory.Settled{What: "The fix has no log.", Why: "It cannot fail."}
	cameBack := func(told string, accepted ...factory.Settled) *safeWorld {
		w := newSafeWorld(t, config.AutoMergeSafe)
		w.brief(t, w.head7, factory.Brief{Summary: "Retries the webhooks.", Review: factory.BriefApproved})
		w.finish(t, store.Done, func(r *factory.Report) {
			first := r.Rounds[0]
			first.Review.Accepted = []factory.Settled{old}
			r.Rounds = append(r.Rounds, factory.Round{Number: 2, Told: told, Gates: first.Gates, Proofs: first.Proofs,
				Review: &factory.Review{Summary: "The fix is right.", Since: "abc", Accepted: accepted,
					AfterDeploy: []factory.Settled{{What: "Look at the first nightly run."}}}})
		})
		w.follow(t)
		return w
	}

	const ciFailed = "Kamar: the CI of your pull request #7 failed on commit abc"
	w := cameBack(ciFailed, old, fresh)
	if v := w.verdict(t); len(w.merged) != 0 || v.Ready || len(v.Missing) != 1 || v.Missing[0] != (Missing{Code: MissReview, Detail: "accepted"}) {
		t.Errorf("with something new accepted: merged = %v, verdict = %+v", w.merged, v)
	}
	if w = cameBack(ciFailed, old); len(w.merged) != 1 || w.merged[0] != "squash "+w.head7 {
		t.Errorf("with nothing new: merged = %v, verdict = %+v", w.merged, w.verdict(t))
	}
	// Briefed again at that commit, it says so at once.
	w = cameBack(ciFailed, old, fresh)
	if err := w.store.SetBrief("acme/api", 7, "", json.RawMessage("")); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.BriefNext(context.Background(), 10); err != nil || n == 0 {
		t.Fatalf("briefed %d, %v", n, err)
	}
	if v := w.verdict(t); len(v.Missing) != 1 || v.Missing[0] != (Missing{Code: MissReview, Detail: "accepted"}) {
		t.Errorf("briefed again, verdict = %+v", v)
	}
	if w = cameBack("", old, fresh); len(w.merged) != 1 {
		t.Errorf("accepted before it first went out: merged = %v, verdict = %+v", w.merged, w.verdict(t))
	}
}

// The round may end while kamar reads GitHub, once the pass brought the briefs up to date.
func TestWhatTheReviewerAcceptsDuringAPassKeepsItFromMerging(t *testing.T) {
	old := factory.Settled{What: "It was not timed.", Why: "It is short."}
	fresh := factory.Settled{What: "The test fails at times.", Why: "It is not of this change."}
	for name, c := range map[string]struct {
		accepted []factory.Settled
		merges   bool
	}{"something new": {[]factory.Settled{old, fresh}, false}, "nothing new": {[]factory.Settled{old}, true}} {
		t.Run(name, func(t *testing.T) {
			w := newSafeWorld(t, config.AutoMergeSafe)
			w.brief(t, w.head7, factory.Brief{Summary: "Retries the webhooks.", Review: factory.BriefApproved})
			approved := func(r *factory.Report) { r.Rounds[0].Review.Accepted = []factory.Settled{old} }
			w.finish(t, store.Done, approved)
			github, ended := w.extra, false
			w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
				if strings.HasSuffix(r.URL.Path, "/commits/"+w.head7+"/check-runs") && !ended {
					ended = true
					w.finish(t, store.Done, func(r *factory.Report) {
						approved(r)
						first := r.Rounds[0]
						r.Rounds = append(r.Rounds, factory.Round{Number: 2, Told: "Kamar: the CI of your pull request #7 failed on commit abc",
							Gates: first.Gates, Proofs: first.Proofs, Review: &factory.Review{Summary: "It failed by chance.", Accepted: c.accepted}})
					})
				}
				return github(rw, r)
			}
			w.follow(t)
			if !ended || len(w.merged) == 1 != c.merges {
				t.Errorf("ended %v, merged = %v, said %q", ended, w.merged, w.said)
			}
		})
	}
}
