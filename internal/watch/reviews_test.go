package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// asked is a pull request of the GitHub of a reviewWorld.
type asked struct {
	number                         int
	author, head, sha, base, state string
	draft                          bool
	updated, merged                time.Time
}

// reviewWorld is a world whose GitHub has the pull requests and checks a test gives it, and fails the test on whatever
// would write there. Its project reviews the pull requests of bob, and its clock is the test's, years ahead for the watcher
// to read each pull request a test moves.
type reviewWorld struct {
	*world
	t      *testing.T
	pulls  []*asked
	checks string
	held   string
	now    time.Time
}

func newReviewWorld(t *testing.T) *reviewWorld {
	w := &reviewWorld{world: newWorld(t), t: t, now: time.Date(2090, 3, 2, 10, 0, 0, 0, time.UTC)}
	w.pulls = []*asked{{number: 8, author: "bob", head: "b8", sha: w.head8, base: "main", state: "open", updated: w.now}}
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodGet {
			t.Errorf("kamar asked GitHub to %s %s: a review writes nothing there", r.Method, r.URL.Path)
			rw.WriteHeader(http.StatusForbidden)
			return true
		}
		switch path := r.URL.Path; {
		case strings.HasSuffix(path, "/pulls"):
			var out []string
			// As GitHub does, the most recently updated first: kamar stops reading at the first older than it asked for.
			for _, p := range slices.SortedStableFunc(slices.Values(w.pulls), func(a, b *asked) int { return b.updated.Compare(a.updated) }) {
				merged := "null"
				if !p.merged.IsZero() {
					merged = fmt.Sprintf("%q", p.merged.Format(time.RFC3339))
				}
				out = append(out, fmt.Sprintf(`{"number":%d,"title":"Pull %d","body":"Closes #3","user":{"login":%q},"state":%q,"draft":%v,`+
					`"head":{"ref":%q,"sha":%q},"base":{"ref":%q,"sha":%q},"html_url":"u","created_at":%q,"updated_at":%q,"merged_at":%s}`, p.number, p.number, p.author,
					p.state, p.draft, p.head, p.sha, p.base, w.base, w.updated.UTC().Add(time.Duration(p.number)*time.Second).Format(time.RFC3339), p.updated.Format(time.RFC3339), merged))
			}
			fmt.Fprintf(rw, "[%s]", strings.Join(out, ","))
		case slices.ContainsFunc(w.pulls, func(p *asked) bool { return strings.HasSuffix(path, fmt.Sprint("/pulls/", p.number)) }):
			i := slices.IndexFunc(w.pulls, func(p *asked) bool { return strings.HasSuffix(path, fmt.Sprint("/pulls/", p.number)) })
			fmt.Fprintf(rw, `{"state":%q,"draft":%v,"mergeable":true,"head":{"sha":%q}}`, w.pulls[i].state, w.pulls[i].draft, w.pulls[i].sha)
		case strings.HasSuffix(path, "/check-runs"):
			fmt.Fprintf(rw, `{"total_count":%d,"check_runs":[%s]}`, strings.Count(w.checks, `"name"`), w.checks)
		case strings.HasSuffix(path, "/status"):
			fmt.Fprint(rw, `{"total_count":0,"statuses":[]}`)
		case strings.HasSuffix(path, "/issues/3"):
			fmt.Fprint(rw, `{"number":3,"title":"Pages are lost","body":"The last page never comes.","state":"open"}`)
		case strings.HasSuffix(path, "/issues/8/comments"):
			fmt.Fprint(rw, `[{"id":1,"user":{"login":"ada"},"body":"Mind the last page.","created_at":"2026-03-01T10:00:00Z"}]`)
		case strings.HasSuffix(path, "/comments"), strings.HasSuffix(path, "/reviews"):
			fmt.Fprint(rw, `[]`)
		default:
			return false
		}
		return true
	}
	w.choose("bob")
	w.watcher.now = func() time.Time { return w.now }
	w.watcher.PlanHeld = func() string { return w.held }
	if err := w.store.SetServerSlots(2); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *reviewWorld) choose(people ...string) {
	w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, Project: "Acme"}},
		Projects: []config.Project{{Name: "Acme", ReviewsOf: people}}})
}

// pass is a pass of the watcher after d.
func (w *reviewWorld) pass(d time.Duration) {
	w.t.Helper()
	w.now = w.now.Add(d)
	if err := w.watcher.Sync(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	if err := w.watcher.ReviewNext(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *reviewWorld) review(number int) *ReviewNow {
	w.t.Helper()
	p, err := w.store.GetPull("acme/api", number)
	if err != nil {
		w.t.Fatal(err)
	}
	v, err := ReviewOf(w.store, p)
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func (w *reviewWorld) want(number int, state, reason string) *ReviewNow {
	w.t.Helper()
	v := w.review(number)
	if v == nil && state != "" || v != nil && (v.State != state || v.Reason != reason) {
		w.t.Fatalf("the review of #%d is %+v, not %s %s", number, v, state, reason)
	}
	if v != nil && v.State == NotReviewed && v.Why == "" {
		w.t.Errorf("#%d is not reviewed and nothing says why", number)
	}
	return v
}

// open is the pull request the one review that waits or runs is of, with what its agent gets; 0 when none is.
func (w *reviewWorld) open() (int, factory.PullAsk) {
	w.t.Helper()
	open, err := w.store.OpenPullReviews()
	if err != nil || len(open) > 1 {
		w.t.Fatalf("the open reviews are %+v, %v", open, err)
	}
	if len(open) == 0 {
		return 0, factory.PullAsk{}
	}
	var ask factory.PullAsk
	if err := json.Unmarshal(open[0].Ask, &ask); err != nil {
		w.t.Fatal(err)
	}
	return open[0].Number, ask
}

// start hands the review that waits to a computer.
func (w *reviewWorld) start() store.Task {
	w.t.Helper()
	// The task #7 is of waits in the queue too, first.
	for {
		task, ok, err := w.store.Claim()
		if err != nil || !ok {
			w.t.Fatalf("no review waits: %v", err)
		}
		if task.Reviews != "" {
			return task
		}
	}
}

func (w *reviewWorld) end(task store.Task, state store.State, r factory.PullReview, failure string) {
	w.t.Helper()
	data, _ := json.Marshal(factory.Report{ID: task.ID, PullReview: &r})
	if err := w.store.Finish(task.ID, state, data, failure); err != nil {
		w.t.Fatal(err)
	}
}

func (w *reviewWorld) done(verdict string) {
	w.t.Helper()
	_, ask := w.open()
	w.end(w.start(), store.Done, factory.PullReview{SHA: ask.HeadSHA, Base: ask.Base, Verdict: verdict, Summary: "It pages.",
		Comment: "Please test the last page."}, "")
}

const checksRun, checksPass, checksFail = `{"name":"test","status":"in_progress"}`, `{"name":"test","status":"completed","conclusion":"success"}`,
	`{"name":"test","status":"completed","conclusion":"failure"}`

func TestAPullRequestIsReviewedOnceItsCommitsAndChecksSettle(t *testing.T) {
	for name, c := range map[string]struct {
		checks string
		// waits says whether it still waits for its checks once the quiet time has passed; ends is what they become then.
		waits      bool
		ends, says string
		after      time.Duration
	}{
		"without checks":                {says: factory.CINone},
		"its checks passed":             {checks: checksPass, says: factory.CIPassed},
		"its checks failed":             {checks: checksFail, says: factory.CIFailed},
		"its checks end later":          {checks: checksRun, waits: true, ends: checksPass, after: 10 * time.Minute, says: factory.CIPassed},
		"its checks run past the hour":  {checks: checksRun, waits: true, ends: checksRun, after: 61 * time.Minute, says: factory.CIRunning},
		"its checks fail while waiting": {checks: checksRun, waits: true, ends: checksFail, after: time.Minute, says: factory.CIFailed},
	} {
		t.Run(name, func(t *testing.T) {
			w := newReviewWorld(t)
			w.checks = c.checks
			w.pass(29 * time.Minute)
			w.want(8, ReviewWaitsCommits, "")
			if n, _ := w.open(); n != 0 {
				t.Fatal("its review started before its commits stopped")
			}
			w.pass(2 * time.Minute)
			if c.waits {
				w.want(8, ReviewWaitsCI, "")
				w.checks = c.ends
				w.pass(c.after)
			}
			w.want(8, ReviewQueued, "")
			n, ask := w.open()
			if n != 8 || ask.CI.State != c.says || ask.HeadSHA != w.head8 || ask.Author != "bob" {
				t.Errorf("the review of #%d is asked with %+v", n, ask)
			}
			if !strings.Contains(ask.Issue, "The last page never comes.") || len(ask.Said) != 1 || ask.Said[0].Body != "Mind the last page." ||
				ask.Conflicts == nil || *ask.Conflicts {
				t.Errorf("its agent does not get what there is of it: %+v", ask)
			}
		})
	}
}

func TestOnlyThePullRequestsOfTheChosenPeopleAreReviewed(t *testing.T) {
	w := newReviewWorld(t)
	w.choose("bob", "ada")
	w.pulls = []*asked{
		{number: 7, author: "bob", head: w.branch7, sha: w.head7, base: "main", state: "open", updated: w.now}, // Of a task of kamar's.
		{number: 8, author: "eve", head: "b8", sha: w.head8, base: "main", state: "open", updated: w.now},
		{number: 9, author: "dependabot[bot]", head: "b9", sha: w.head8, base: "main", state: "open", updated: w.now},
		{number: 10, author: "ada", head: "b10", sha: w.head8, base: "main", state: "open", draft: true, updated: w.now},
	}
	w.pass(2 * time.Hour)
	for _, p := range w.pulls {
		if v := w.review(p.number); v != nil {
			t.Errorf("#%d is to review: %+v", p.number, v)
		}
	}
	if n, _ := w.open(); n != 0 {
		t.Fatalf("kamar reviews #%d", n)
	}
	w.pulls[3].draft, w.pulls[3].updated = false, w.now
	w.pass(31 * time.Minute)
	if n, _ := w.open(); n != 10 {
		t.Errorf("no longer a draft, kamar reviews #%d and not #10", n)
	}
	for _, bot := range []string{"dependabot[bot]", "renovate"} {
		if _, err := config.Reviewed([]string{bot}); err == nil {
			t.Errorf("%s can be chosen", bot)
		}
	}
}

func TestThePullRequestsAlreadyOpenOfSomeoneJustChosenAreReviewedOneAtATime(t *testing.T) {
	w := newReviewWorld(t)
	w.choose()
	for i := range 3 {
		w.pulls = append(w.pulls, &asked{number: 20 + i, author: "ada", head: fmt.Sprint("a", i), sha: w.head8, base: "main", state: "open",
			updated: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
	}
	w.pass(time.Hour)
	w.choose("ada")
	var order []int
	for range 3 {
		w.pass(time.Minute)
		n, _ := w.open()
		order = append(order, n)
		w.pass(time.Minute)
		if again, _ := w.open(); again != n {
			t.Fatalf("while #%d waits kamar goes on to #%d", n, again)
		}
		task := w.start()
		w.pass(time.Minute)
		w.want(n, ReviewRunning, "")
		if again, _ := w.open(); again != n {
			t.Fatalf("while #%d is reviewed kamar goes on to #%d", n, again)
		}
		w.end(task, store.Done, factory.PullReview{SHA: w.head8, Base: "main", Verdict: factory.PullMerge, Summary: "Fine."}, "")
	}
	w.pass(time.Minute)
	if n, _ := w.open(); n != 0 || !slices.Equal(order, []int{20, 21, 22}) {
		t.Errorf("kamar reviewed %v, and then #%d", order, n)
	}
}

func TestNewCommitsOrAnotherBaseHaveItReviewedAgainKnowingWhatWasAsked(t *testing.T) {
	knows := func(t *testing.T, w *reviewWorld, sha, base string) {
		t.Helper()
		n, ask := w.open()
		if n != 8 || ask.HeadSHA != sha || ask.Base != base || ask.Before == nil || ask.Before.Comment != "Please test the last page." || ask.Before.SHA != w.head8 {
			t.Errorf("the second review of #%d is asked with %+v", n, ask)
		}
	}
	t.Run("commits after it", func(t *testing.T) {
		w := newReviewWorld(t)
		w.pass(31 * time.Minute)
		w.done(factory.PullChange)
		if v := w.want(8, ReviewedNow, ""); !v.Current || v.Review.Verdict != factory.PullChange {
			t.Errorf("the review is %+v", v)
		}
		w.pass(time.Minute)
		if n, _ := w.open(); n != 0 {
			t.Fatal("reviewed as it is, it is reviewed again")
		}
		w.pulls[0].sha, w.pulls[0].updated = w.head7, w.now
		w.pass(time.Minute)
		if v := w.want(8, ReviewWaitsCommits, ""); v.Current || v.Review == nil {
			t.Errorf("with new commits the review it had is %+v", v)
		}
		w.pass(31 * time.Minute)
		knows(t, w, w.head7, "main")
	})
	t.Run("commits while it runs", func(t *testing.T) {
		w := newReviewWorld(t)
		w.pass(31 * time.Minute)
		task := w.start()
		w.pulls[0].sha, w.pulls[0].updated = w.head7, w.now
		w.pass(time.Minute)
		w.pass(31 * time.Minute)
		if v := w.want(8, ReviewRunning, ""); v.Task != task.ID {
			t.Errorf("the review that runs is %+v", v)
		}
		w.end(task, store.Done, factory.PullReview{SHA: w.head8, Base: "main", Verdict: factory.PullChange, Summary: "x", Comment: "Please test the last page."}, "")
		if v := w.review(8); v.State == ReviewedNow || v.Current || v.Review == nil || v.Review.SHA != w.head8 {
			t.Errorf("the review of the earlier commit stands as %+v", v)
		}
		w.pass(time.Minute)
		knows(t, w, w.head7, "main")
	})
	t.Run("another base", func(t *testing.T) {
		w := newReviewWorld(t)
		w.pass(31 * time.Minute)
		w.done(factory.PullMerge)
		w.pulls[0].base, w.pulls[0].updated = "next", w.now
		w.pass(time.Minute)
		if v := w.review(8); v.State == ReviewedNow || v.Current {
			t.Errorf("the review on another base stands as %+v", v)
		}
		w.pass(31 * time.Minute)
		knows(t, w, w.head8, "next")
	})
	t.Run("commits while it waits in the queue", func(t *testing.T) {
		w := newReviewWorld(t)
		w.pass(31 * time.Minute)
		w.pulls[0].sha, w.pulls[0].updated = w.head7, w.now
		w.pass(time.Minute)
		w.want(8, ReviewWaitsCommits, "")
		w.pass(31 * time.Minute)
		if n, ask := w.open(); n != 8 || ask.HeadSHA != w.head7 {
			t.Errorf("kamar reviews #%d at %s", n, ask.HeadSHA)
		}
	})
}

func TestAPullRequestKamarCannotReviewSaysWhyAndIsReviewedOnceItCan(t *testing.T) {
	t.Run("the plan's limit", func(t *testing.T) {
		w := newReviewWorld(t)
		w.held = "the plan is at 95%"
		w.pass(31 * time.Minute)
		if v := w.want(8, NotReviewed, NoPlan); v.Why != w.held {
			t.Errorf("it says %q", v.Why)
		}
		w.held = ""
		w.pass(time.Minute)
		w.want(8, ReviewQueued, "")
		// The limit reached halfway counts neither as a failure nor as one of the day's.
		for range 4 {
			w.end(w.start(), store.Failed, factory.PullReview{PlanFull: true}, "the plan is full")
			w.pass(time.Minute)
			w.want(8, ReviewQueued, "")
		}
	})
	t.Run("the most of a day", func(t *testing.T) {
		w := newReviewWorld(t)
		shas := []string{w.head8, w.head7, w.base, w.head6}
		for _, sha := range shas[:3] {
			w.pulls[0].sha, w.pulls[0].updated = sha, w.now
			w.pass(time.Minute)
			w.pass(31 * time.Minute)
			w.done(factory.PullChange)
		}
		w.pulls[0].sha, w.pulls[0].updated = shas[3], w.now
		w.pass(time.Minute)
		w.pass(31 * time.Minute)
		if v := w.want(8, NotReviewed, NoMore); v.Until == nil || v.Until.Before(w.now) {
			t.Errorf("it waits until %v", v.Until)
		}
		w.pass(24 * time.Hour)
		if n, ask := w.open(); n != 8 || ask.HeadSHA != shas[3] {
			t.Errorf("the next day kamar reviews #%d at %s", n, ask.HeadSHA)
		}
	})
	t.Run("no computer", func(t *testing.T) {
		w := newReviewWorld(t)
		if err := w.store.SetServerSlots(0); err != nil {
			t.Fatal(err)
		}
		w.pass(31 * time.Minute)
		w.want(8, NotReviewed, NoComputer)
		if err := w.store.SetServerSlots(1); err != nil {
			t.Fatal(err)
		}
		w.pass(time.Minute)
		w.want(8, ReviewQueued, "")
	})
	t.Run("two failures", func(t *testing.T) {
		w := newReviewWorld(t)
		w.pass(31 * time.Minute)
		w.end(w.start(), store.Failed, factory.PullReview{}, "it broke")
		w.pass(time.Minute)
		w.want(8, ReviewQueued, "")
		w.end(w.start(), store.Failed, factory.PullReview{}, "it broke again")
		w.pass(time.Minute)
		if v := w.want(8, NotReviewed, NoLuck); !strings.Contains(v.Why, "it broke again") {
			t.Errorf("it says %q", v.Why)
		}
		w.pass(time.Hour)
		w.want(8, ReviewQueued, "")
	})
}

func TestAReviewAskedByHandSkipsTheWaitAndTheDaysMost(t *testing.T) {
	w := newReviewWorld(t)
	w.checks = checksRun
	w.pass(time.Minute)
	w.want(8, ReviewWaitsCommits, "")
	ask := func() error {
		p, _ := w.store.GetPull("acme/api", 8)
		return AskReview(w.store, w.watcher.Config.Get(), w.src, p)
	}
	for range 4 {
		if err := ask(); err != nil {
			t.Fatal(err)
		}
		if v := w.want(8, ReviewQueued, ""); !v.Asked || v.Until != nil {
			t.Errorf("just asked, its review is %+v", v)
		}
		w.pass(time.Second)
		w.want(8, ReviewQueued, "")
		w.done(factory.PullMerge)
		w.pass(time.Second)
		w.want(8, ReviewedNow, "")
	}
	w.choose("ada")
	if err := ask(); err == nil || !strings.Contains(err.Error(), "bob") {
		t.Errorf("the pull request of someone nobody chose can be reviewed: %v", err)
	}
	w.choose("bob")
	w.pulls[0].state = "closed"
	w.pass(time.Second)
	if err := ask(); err == nil {
		t.Error("a closed pull request can be reviewed")
	}
}

func TestAReviewStopsOnceItsPullRequestIsClosed(t *testing.T) {
	w := newReviewWorld(t)
	w.pass(31 * time.Minute)
	task := w.start()
	w.pulls[0].state, w.pulls[0].updated = "closed", w.now
	w.pass(time.Minute)
	if asked, err := w.store.StopAsked(task.ID); err != nil || !asked {
		t.Errorf("the review of a closed pull request goes on: %v", err)
	}
	w.end(task, store.Cancelled, factory.PullReview{}, "stopped")
	if n, _ := w.open(); n != 0 {
		t.Errorf("the review of #%d keeps its slot", n)
	}
}

func TestAPullRequestOnTheBranchOfAnotherSaysWhichGoesBefore(t *testing.T) {
	w := newReviewWorld(t)
	w.pulls = append(w.pulls, &asked{number: 12, author: "eve", head: "b12", sha: w.head7, base: "main", state: "open", updated: w.now})
	w.pulls[0].base = "b12"
	w.pass(31 * time.Minute)
	if n, ask := w.open(); n != 8 || ask.After != 12 {
		t.Errorf("the review of #%d goes after #%d, not #12", n, ask.After)
	}
}

// The review runs as any task does, by the worker of the queue: while its agent works the watcher goes on with the other
// pull requests, and what it changed goes with its worktree.
func TestTheWatcherGoesOnWhileAReviewRuns(t *testing.T) {
	w := newReviewWorld(t)
	w.store.Cancel(w.taskID, store.Stop{By: store.StopByUser})
	gate := filepath.Join(t.TempDir(), "gate")
	bin := filepath.Join(t.TempDir(), "claude")
	answer, _ := json.Marshal(map[string]any{"type": "result", "subtype": "success", "result": "x", "session_id": "r", "num_turns": 1,
		"structured_output": map[string]any{"verdict": "merge", "summary": "It pages.", "findings": []any{}, "comment": "", "decisions": []any{},
			"deploy": "", "unchecked": []any{}, "ran": []any{map[string]any{"command": "sh check.sh", "result": "all passed"}}}})
	script := "#!/bin/sh\ncat > /dev/null\necho changed > pager.go; echo x > tried.txt; pwd > " + gate + ".started\n" +
		"while [ ! -e " + gate + " ]; do sleep 0.02; done\ncat <<'END'\n" + string(answer) + "\nEND\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f := w.watcher.Factory
	f.Runner.Binary = bin
	refs := git(t, w.src, "for-each-ref")
	w.pass(31 * time.Minute)
	task := w.start()
	ended := make(chan error, 1)
	go func() {
		_, err := (queue.Exec{Store: w.store, Factory: f}).Run(context.Background(), task, nil)
		ended <- err
	}()
	for i := 0; ; i++ {
		if _, err := os.Stat(gate + ".started"); err == nil {
			break
		}
		select {
		case err := <-ended:
			t.Fatalf("the review ended before its agent started: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
		if i > 1500 {
			t.Fatal("the agent never started")
		}
	}
	w.pulls = append(w.pulls, &asked{number: 9, author: "eve", head: "b9", sha: w.head7, base: "main", state: "open", updated: w.now})
	w.pass(time.Minute)
	if p, err := w.store.GetPull("acme/api", 9); err != nil || !p.Pull.Open() {
		t.Errorf("another pull request is not followed meanwhile: %+v, %v", p, err)
	}
	w.pulls[1].state, w.pulls[1].updated, w.pulls[1].merged = "closed", w.now, w.now
	w.pass(time.Minute)
	if p, err := w.store.GetPull("acme/api", 9); err != nil || p.Pull.Merged == nil {
		t.Errorf("another pull request was merged and kamar did not see it: %+v, %v", p, err)
	}
	w.want(8, ReviewRunning, "")
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	v := w.want(8, ReviewedNow, "")
	if !v.Current || v.Review.Verdict != factory.PullMerge || len(v.Review.Ran) != 1 {
		t.Errorf("the review is %+v", v.Review)
	}
	dir, _ := os.ReadFile(gate + ".started")
	if _, err := os.Stat(strings.TrimSpace(string(dir))); !os.IsNotExist(err) {
		t.Errorf("its worktree is still there: %v", err)
	}
	if now := git(t, w.src, "for-each-ref"); now != refs {
		t.Errorf("the review left something in the repository:\n%s\nbefore:\n%s", now, refs)
	}
}
