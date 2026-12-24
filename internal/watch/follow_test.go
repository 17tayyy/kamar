package watch

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// conflictWorld is a world where another pull request, #9, merged into main first and changed retry.go, which #7, the
// task's, adds too: GitHub says of each open pull request what states has, and of #7's base the commit ghBase, main's
// head unless a test makes it older.
type conflictWorld struct {
	*world
	states map[int]string
	// gone says how GitHub has a pull request that is no longer open: "merged" or "closed".
	gone    map[int]string
	baseSHA string
	ghBase  string
	said    *[]string
}

func newConflictWorld(t *testing.T) *conflictWorld {
	t.Helper()
	w := newWorld(t)
	c := &conflictWorld{world: w, states: map[int]string{7: "dirty", 8: "clean"}, gone: map[int]string{}, said: &[]string{}}
	c.moveBase(t, "Retry with backoff (#9)")
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		var n int
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			rw.Write([]byte(`{"check_runs":[]}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		case r.Method == http.MethodGet && func() bool { _, err := fmt.Sscanf(r.URL.Path, "/repos/acme/api/pulls/%d", &n); return err == nil }() &&
			!strings.Contains(strings.TrimPrefix(r.URL.Path, "/repos/acme/api/pulls/"), "/"):
			head := map[int]string{7: w.head7, 8: w.head8}[n]
			mergeable := map[string]string{"dirty": "false", "unknown": "null"}[c.states[n]]
			if mergeable == "" {
				mergeable = "true"
			}
			state := map[bool]string{true: "closed", false: "open"}[c.gone[n] != ""]
			fmt.Fprintf(rw, `{"state":%q,"draft":false,"merged":%v,"mergeable":%s,"mergeable_state":%q,"head":{"sha":%q},"base":{"ref":"main","sha":%q}}`,
				state, c.gone[n] == "merged", mergeable, c.states[n], head, c.ghBase)
		default:
			return false
		}
		return true
	}
	w.watcher.Say = func(s string) { *c.said = append(*c.said, s) }
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.done(t)
	return c
}

// moveBase has a pull request merge into main that changes retry.go, as #7 does.
func (c *conflictWorld) moveBase(t *testing.T, subject string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.src, "retry.go"), []byte("package api\n\n// "+subject+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, c.src, "add", "retry.go")
	git(t, c.src, "commit", "--quiet", "-m", subject)
	c.baseSHA = git(t, c.src, "rev-parse", "HEAD")
	c.ghBase = c.baseSHA
}

// done has the task's run end done, as it does after each round.
func (c *conflictWorld) done(t *testing.T) {
	t.Helper()
	c.store.Start(c.taskID)
	if err := c.store.Finish(c.taskID, store.Done, []byte(`{"Worktree":{"Dir":"/w"},"Rounds":[{"Agent":{"SessionID":"s"}}]}`), ""); err != nil {
		t.Fatal(err)
	}
}

func (c *conflictWorld) follow(t *testing.T) store.Task {
	t.Helper()
	if err := c.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, err := c.store.Get(c.taskID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestAPullRequestThatConflictsWithItsBaseHasItsTaskCatchUpOncePerHeadAndBase(t *testing.T) {
	c := newConflictWorld(t)
	task := c.follow(t)
	if task.State != store.Queued || !strings.HasPrefix(task.Reply, BaseFix+" #7, main, moved on to "+c.baseSHA[:7]) {
		t.Fatalf("the task does not go on to catch up with its base: %s %q", task.State, task.Reply)
	}
	for _, want := range []string{"Retry with backoff (#9)", "The files that conflict:\n- retry.go\n", "Merge main into your branch with git merge origin/main: kamar fetched it before this round", "run your gates again", "keeping what both sides meant"} {
		if !strings.Contains(task.Reply, want) {
			t.Errorf("the task is not told %q:\n%s", want, task.Reply)
		}
	}
	if tries, _, _ := c.store.Flag("basefix:" + c.taskID); !strings.HasPrefix(tries, "1 "+c.head7+" "+c.baseSHA+" ") {
		t.Errorf("the try is not counted: %q", tries)
	}
	if replies, _ := c.store.RepliesOf(c.taskID); len(replies) != 1 || replies[0].By != store.ByKamar || replies[0].After != store.Done {
		t.Errorf("replies = %+v", replies)
	}
	t.Logf("kamar said: %q\nthe task's reply:\n%s", *c.said, task.Reply)

	c.done(t)
	if task := c.follow(t); task.State != store.Done {
		t.Errorf("the task goes on again for the same head and base: %s", task.State)
	}

	c.moveBase(t, "Retry only idempotent webhooks (#10)")
	task = c.follow(t)
	if task.State != store.Queued || !strings.Contains(task.Reply, "Retry only idempotent webhooks (#10)") {
		t.Errorf("the task does not go on with a new base: %s %q", task.State, task.Reply)
	}
	if tries, _, _ := c.store.Flag("basefix:" + c.taskID); !strings.HasPrefix(tries, "2 "+c.head7+" "+c.baseSHA+" ") {
		t.Errorf("the second try is not counted: %q", tries)
	}
	if len(*c.said) != 2 || !strings.Contains((*c.said)[0], "goes on to bring it up to date (1 of 2)") || !strings.Contains((*c.said)[1], "(2 of 2)") {
		t.Errorf("kamar said %q", *c.said)
	}
}

func TestAtTheLimitKamarLeavesTheConflictToTheUser(t *testing.T) {
	c := newConflictWorld(t)
	for i := range BaseFixes {
		if task := c.follow(t); task.State != store.Queued {
			t.Fatalf("try %d: %s", i+1, task.State)
		}
		c.done(t)
		c.moveBase(t, fmt.Sprintf("Another change to retry.go (#%d)", 10+i))
	}
	task := c.follow(t)
	if task.State != store.NeedsHuman || !strings.Contains(task.Error, "#7 still conflicts with main after kamar had its agent bring it up to date 2 times") {
		t.Fatalf("at the limit the task does not wait for the user with why: %s %q %q", task.State, task.Error, task.Reply)
	}
	if replies, _ := c.store.RepliesOf(c.taskID); len(replies) != BaseFixes {
		t.Errorf("kamar had the task go on %d times", len(replies))
	}
	if last := (*c.said)[len(*c.said)-1]; !strings.Contains(last, "task "+c.taskID+" waits for you") {
		t.Errorf("kamar said %q", *c.said)
	}
	said := len(*c.said)
	if task := c.follow(t); task.State != store.NeedsHuman || len(*c.said) != said {
		t.Errorf("the task held is held again: %s %q", task.State, *c.said)
	}
	t.Logf("kamar said: %q\nthe task waits with: %s", *c.said, task.Error)
}

func TestAPullRequestWithoutConflictsDoesNotHaveItsTaskCatchUp(t *testing.T) {
	c := newConflictWorld(t)
	for _, state := range []string{"clean", "behind", "unstable", "blocked", "unknown"} {
		c.states[7] = state
		if task := c.follow(t); task.State != store.Done || task.Reply != "" {
			t.Errorf("%s: the task goes on: %s %q", state, task.State, task.Reply)
		}
	}
	if tries, _, _ := c.store.Flag("basefix:" + c.taskID); tries != "" {
		t.Errorf("a pull request without conflicts spends a try: %q", tries)
	}
	c.states[7] = "dirty"
	if task := c.follow(t); task.State != store.Queued {
		t.Errorf("the same pull request with conflicts does not have its task go on: %s", task.State)
	}
}

func TestAPullRequestThatIsNotATasksDoesNotCatchUp(t *testing.T) {
	c := newConflictWorld(t)
	c.states[8] = "dirty"
	c.store.SetFlag(AutoMerge("acme/api", 8), "squash")
	other, _ := c.store.Add(store.Task{Source: c.src, Text: "Page the results"})
	c.store.Start(other.ID)
	c.store.Finish(other.ID, store.Done, []byte(`{"Worktree":{"Dir":"/w"},"Rounds":[{"Agent":{"SessionID":"s"}}]}`), "")

	task := c.follow(t)
	if task.State != store.Queued {
		t.Fatalf("the task's pull request does not catch up: %s", task.State)
	}
	if o, _ := c.store.Get(other.ID); o.State != store.Done || o.Reply != "" {
		t.Errorf("a task with no pull request goes on for #8: %s %q", o.State, o.Reply)
	}
	if eight, _ := c.store.GetPull("acme/api", 8); eight.TaskID != "" {
		t.Fatalf("#8 is a task's: %+v", eight)
	}
	for _, s := range *c.said {
		if strings.Contains(s, "#8") {
			t.Errorf("kamar did something with #8: %q", s)
		}
	}
	if len(*c.said) != 1 {
		t.Errorf("kamar said %q", *c.said)
	}
}

func TestTrustCountsTheRoundThatCaughtUpAsKamarsOwn(t *testing.T) {
	c := newConflictWorld(t)
	task := c.follow(t)
	if task.State != store.Queued {
		t.Fatalf("the task does not go on: %s", task.State)
	}
	// The round its agent runs with what kamar told it, as the factory records it.
	r := factory.Report{Rounds: []factory.Round{{}, {Told: strings.TrimSpace(task.Reply)}}}
	task.Report, _ = json.Marshal(r)
	task.State = store.Done
	replies, _ := c.store.RepliesOf(c.taskID)
	m := metrics.Measure(metrics.Input{Task: task, Repo: "acme/api", Replies: replies}, time.UTC)
	if !slices.Equal(m.Reasons, []string{metrics.ForTask, metrics.ForBase}) {
		t.Errorf("reasons = %v", m.Reasons)
	}
	if m.Interventions.Kamar != 1 || m.Interventions.Total != 0 {
		t.Errorf("interventions = %+v", m.Interventions)
	}
	t.Logf("reasons %v, interventions %+v", m.Reasons, m.Interventions)
}

func TestTheTaskIsToldOfTheBaseAsItIsNowNotAsGitHubLastSawIt(t *testing.T) {
	c := newConflictWorld(t)
	// GitHub's base.sha stays where main was at #7's last push, before #9 merged.
	c.ghBase = c.merge6
	task := c.follow(t)
	if task.State != store.Queued {
		t.Fatalf("the task does not go on: %s", task.State)
	}
	for _, want := range []string{"moved on to " + c.baseSHA[:7], "Retry with backoff (#9)", "The files that conflict:\n- retry.go\n", "git merge origin/main"} {
		if !strings.Contains(task.Reply, want) {
			t.Errorf("the task is not told %q:\n%s", want, task.Reply)
		}
	}
	if strings.Contains(task.Reply, c.merge6[:7]) {
		t.Errorf("the task is told of the base GitHub last saw, %s:\n%s", c.merge6[:7], task.Reply)
	}
	t.Logf("the task's reply:\n%s", task.Reply)
}

func TestARoundThatEndsDoneWithTheConflictStillThereLeavesItToTheUser(t *testing.T) {
	c := newConflictWorld(t)
	if task := c.follow(t); task.State != store.Queued {
		t.Fatalf("the task does not go on: %s", task.State)
	}
	c.done(t)
	if task := c.follow(t); task.State != store.Done {
		t.Fatalf("a round just ended, whose commit may not be pushed yet, is left to the user: %s %q", task.State, task.Error)
	}
	c.watcher.now = func() time.Time { return time.Now().Add(baseSettle + time.Minute) }
	task := c.follow(t)
	if task.State != store.NeedsHuman || !strings.Contains(task.Error, "#7 still conflicts with main: its agent did not bring it up to date") {
		t.Fatalf("the round that settled nothing does not leave the task to the user: %s %q", task.State, task.Error)
	}
	if replies, _ := c.store.RepliesOf(c.taskID); len(replies) != 1 {
		t.Errorf("kamar had the task go on %d times", len(replies))
	}
	t.Logf("kamar said: %q\nthe task waits with: %s", *c.said, task.Error)
}

// queuedToCatchUp has #7's task, done at 10:00 the day before, go on to bring #7 up to date, and returns it as it was
// before.
func (c *conflictWorld) queuedToCatchUp(t *testing.T) store.Task {
	t.Helper()
	c.store.SetPR(c.taskID, 7, "https://github.com/acme/api/pull/7")
	if _, err := c.store.DB().Exec(`UPDATE tasks SET finished_at = ? WHERE id = ?`, "2026-11-24T10:00:00Z", c.taskID); err != nil {
		t.Fatal(err)
	}
	before, _ := c.store.Get(c.taskID)
	if task := c.follow(t); task.State != store.Queued || !strings.HasPrefix(task.Reply, BaseFix) {
		t.Fatalf("the task does not go on to catch up: %s %q", task.State, task.Reply)
	}
	return before
}

// serve runs kamar's queue on the task until its agent starts or the task is given back without running, and says
// whether its agent started and how many times kamar went to push.
func (c *conflictWorld) serve(t *testing.T) (started bool, pushes int) {
	t.Helper()
	var mu sync.Mutex
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	e := queue.Exec{Store: c.store, Factory: c.watcher.Factory,
		Publisher: func(context.Context, string) (factory.Publisher, error) {
			mu.Lock()
			defer mu.Unlock()
			pushes++
			return nil, fmt.Errorf("no pushing in a test")
		},
		OnStart: func(context.Context, string) { mu.Lock(); started = true; mu.Unlock(); cancel() }}
	q := &queue.Worker{Exec: e, Agents: 1, Every: 20 * time.Millisecond, Stale: c.watcher.Stale,
		Say: func(s string) { mu.Lock(); *c.said = append(*c.said, s); mu.Unlock() }}
	go func() {
		for ctx.Err() == nil {
			// A task that runs is the agent's start to wait for, which OnStart hears.
			if task, _ := c.store.Get(c.taskID); task.State != store.Queued && task.State != store.Running {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if err := q.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatal("the queue neither ran the task nor gave it back")
	}
	mu.Lock()
	defer mu.Unlock()
	return started, pushes
}

// measure is how trust counts the task now.
func (c *conflictWorld) measure(t *testing.T) metrics.Task {
	t.Helper()
	task, _ := c.store.Get(c.taskID)
	replies, _ := c.store.RepliesOf(c.taskID)
	return metrics.Measure(metrics.Input{Task: task, Repo: "acme/api", Replies: replies}, time.UTC)
}

func TestACatchUpWhosePullRequestSettledBeforeItRanGivesTheTaskBackAsDone(t *testing.T) {
	for _, how := range []string{"merged", "closed", "brought up to date"} {
		t.Run(how, func(t *testing.T) {
			c := newConflictWorld(t)
			before := c.queuedToCatchUp(t)
			trust := c.measure(t)
			if how == "brought up to date" {
				c.states[7] = "clean"
			} else {
				c.gone[7] = how
			}
			prompts, _ := os.ReadDir(c.prompts)

			started, pushes := c.serve(t)
			task, _ := c.store.Get(c.taskID)
			if task.State != store.Done || task.Reply != "" || !task.Finished.Equal(before.Finished) || !task.Started.Equal(before.Started) {
				t.Fatalf("the task is not done as it was: %s %q, finished %s (was %s), started %s (was %s)",
					task.State, task.Reply, task.Finished, before.Finished, task.Started, before.Started)
			}
			if after, _ := os.ReadDir(c.prompts); started || pushes != 0 || len(after) != len(prompts) {
				t.Errorf("the agent ran (%v, %d prompts) or kamar went to push (%d times)", started, len(after)-len(prompts), pushes)
			}
			if replies, _ := c.store.RepliesOf(c.taskID); len(replies) != 0 {
				t.Errorf("kamar's going on is still kept: %+v", replies)
			}
			if tries, _, _ := c.store.Flag("basefix:" + c.taskID); tries != "0" {
				t.Errorf("the catch-up that did not run spent a try: %q", tries)
			}
			m := c.measure(t)
			if m.Rounds != 1 || m.Interventions.Kamar != 0 || m.Interventions.Total != 0 || !m.Autonomous && trust.Autonomous ||
				!slices.Equal(m.Reasons, []string{metrics.ForTask}) {
				t.Errorf("trust counts a round or an intervention: rounds %d %v, interventions %+v", m.Rounds, m.Reasons, m.Interventions)
			}
			said := strings.Join(*c.said, "\n")
			if !strings.Contains(said, "before task "+c.taskID+" brought it up to date: the task is done again, as it was") {
				t.Errorf("kamar does not say it:\n%s", said)
			}
			t.Logf("before: %s finished %s; after: %s finished %s; trust: rounds %d %v, interventions %+v\nkamar said:\n%s",
				before.State, before.Finished, task.State, task.Finished, m.Rounds, m.Reasons, m.Interventions, said)
		})
	}
}

func TestACatchUpWhosePullRequestStillConflictsRunsAsBefore(t *testing.T) {
	c := newConflictWorld(t)
	c.queuedToCatchUp(t)
	started, _ := c.serve(t)
	task, _ := c.store.Get(c.taskID)
	if !started || task.State == store.Queued || task.State == store.Done {
		t.Fatalf("the catch-up did not run: started %v, %s", started, task.State)
	}
	if replies, _ := c.store.RepliesOf(c.taskID); len(replies) != 1 || replies[0].By != store.ByKamar {
		t.Errorf("replies = %+v", replies)
	}
	for _, s := range *c.said {
		if strings.Contains(s, "done again") {
			t.Errorf("kamar gave the task back: %q", s)
		}
	}
	t.Logf("the queue took it: %s %q\nkamar said: %q", task.State, task.Error, *c.said)
}

func TestTheWatcherGivesBackACatchUpWhosePullRequestWasMergedWithoutWaitingForItsTurn(t *testing.T) {
	c := newConflictWorld(t)
	before := c.queuedToCatchUp(t)
	c.gone[7] = "merged"
	task := c.follow(t)
	if task.State != store.Done || task.Reply != "" || !task.Finished.Equal(before.Finished) {
		t.Fatalf("the task is not done as it was: %s %q, finished %s (was %s)", task.State, task.Reply, task.Finished, before.Finished)
	}
	if replies, _ := c.store.RepliesOf(c.taskID); len(replies) != 0 {
		t.Errorf("kamar's going on is still kept: %+v", replies)
	}
	if task := c.follow(t); task.State != store.Done {
		t.Errorf("the merged pull request has its task go on again: %s", task.State)
	}
	t.Logf("kamar said: %q", *c.said)
}

func TestACatchUpQueuedBeforeKamarKeptWhenItEndedIsGivenBackAtWhenItWentOn(t *testing.T) {
	c := newConflictWorld(t)
	c.queuedToCatchUp(t)
	c.store.SetFlag("basefix:"+c.taskID, "1 "+c.head7+" "+c.baseSHA)
	c.gone[7] = "merged"
	task := c.follow(t)
	replies, _ := c.store.RepliesOf(c.taskID)
	if task.State != store.Done || task.Finished.IsZero() || len(replies) != 0 {
		t.Fatalf("the task is not done again: %s finished %s, replies %+v", task.State, task.Finished, replies)
	}
}

// endedUnpushed has #7's task, queued to catch up, run its round and end as kamar leaves one whose push was refused:
// needing a person, with what its round was told, after a round of review. It returns the task as it ended.
func (c *conflictWorld) endedUnpushed(t *testing.T) store.Task {
	t.Helper()
	queued, _ := c.store.Get(c.taskID)
	if err := c.store.Start(c.taskID); err != nil {
		t.Fatal(err)
	}
	r := factory.Report{Worktree: repo.Worktree{Dir: "/w", Branch: c.branch7}, Commits: []string{"abc"},
		Rounds: []factory.Round{{Number: 1}, {Number: 2, Told: queued.Reply}, {Number: 3}}}
	r.MarkUnpushed("updating its pull request: pushing " + c.branch7 + ": stale info")
	data, _ := json.Marshal(r)
	if err := c.store.Finish(c.taskID, store.NeedsHuman, data, "updating its pull request: pushing "+c.branch7+": stale info"); err != nil {
		t.Fatal(err)
	}
	task, _ := c.store.Get(c.taskID)
	return task
}

func TestACatchUpWhosePullRequestWasMergedWhileItRanIsDoneAndWhatGoesAfterItStartsAlone(t *testing.T) {
	for _, how := range []string{"heard as it ends", "found by the watcher"} {
		t.Run(how, func(t *testing.T) {
			c := newConflictWorld(t)
			c.queuedToCatchUp(t)
			next, err := c.store.Add(store.Task{Source: c.src, Text: "Page the webhooks", State: store.Backlog, Start: store.Auto,
				After: []string{c.taskID}, WantsPR: true})
			if err != nil {
				t.Fatal(err)
			}
			auto := &queue.Autostart{Store: c.store, Agents: 1, Settings: func() config.Autostart { return config.Autostart{On: true} }}
			ended := c.endedUnpushed(t)
			if ended.State != store.NeedsHuman {
				t.Fatalf("the round ended %s", ended.State)
			}
			// The user merges #7 while the round runs.
			c.gone[7] = "merged"
			if how == "heard as it ends" {
				if !c.watcher.Settle(context.Background(), c.taskID) {
					t.Fatal("Settle did not close the task")
				}
			} else {
				c.closed7 = true
				if err := c.watcher.Sync(context.Background()); err != nil {
					t.Fatal(err)
				}
				// Until the watcher looks, the task needs a person, and what goes after it does not start.
				if _, err := auto.Pass(time.Now()); err != nil {
					t.Fatal(err)
				}
				if got, _ := c.store.Get(next.ID); got.State != store.Backlog {
					t.Fatalf("before the watcher looked, the task that goes after it is %s", got.State)
				}
				c.follow(t)
			}
			task, _ := c.store.Get(c.taskID)
			var r factory.Report
			json.Unmarshal(task.Report, &r)
			if task.State != store.Done || task.Error != "" || task.Stopped != nil || r.NeedsHuman || r.Unpushed != nil || r.Why != "" {
				t.Fatalf("the task is not done: %s %q, stopped %+v, report needs a person %v, unpushed %+v, why %q",
					task.State, task.Error, task.Stopped, r.NeedsHuman, r.Unpushed, r.Why)
			}
			if len(r.Rounds) != 3 {
				t.Errorf("the rounds that ran are not kept: %d", len(r.Rounds))
			}
			if replies, _ := c.store.RepliesOf(c.taskID); len(replies) != 1 || replies[0].By != store.ByKamar {
				t.Errorf("replies = %+v", replies)
			}
			m := c.measure(t)
			if m.Interventions.Total != 0 || m.Interventions.Kamar != 1 {
				t.Errorf("trust counts a person: %+v", m.Interventions)
			}
			said := strings.Join(*c.said, "\n")
			if !strings.Contains(said, "#7 was merged while task "+c.taskID+" brought it up to date: the task is done, and what its round changed is left out") {
				t.Errorf("kamar does not say it:\n%s", said)
			}
			c.closed7 = true
			if err := c.watcher.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := auto.Pass(time.Now()); err != nil {
				t.Fatal(err)
			}
			if got, _ := c.store.Get(next.ID); got.State != store.Queued || got.Start != store.Auto {
				t.Errorf("the task that goes after it is %s, started %s", got.State, got.Start)
			}
			if again := c.follow(t); again.State != store.Done {
				t.Errorf("following again, the task is %s", again.State)
			}
			t.Logf("ended: %s %q; after: %s; kamar said:\n%s", ended.State, ended.Error, task.State, said)
		})
	}
}

func TestACatchUpThatEndedNeedingAPersonWhileItsPullRequestIsOpenWaitsForThem(t *testing.T) {
	c := newConflictWorld(t)
	c.queuedToCatchUp(t)
	c.endedUnpushed(t)
	if c.watcher.Settle(context.Background(), c.taskID) {
		t.Error("Settle closed a task whose pull request is open")
	}
	if task := c.follow(t); task.State != store.NeedsHuman {
		t.Errorf("the task is %s", task.State)
	}
}

func TestARoundThatFixedWhatItsBaseBrokeWhosePullRequestWasMergedSaysTheBaseMayBeBrokenAndWaits(t *testing.T) {
	c := newConflictWorld(t)
	c.queuedToCatchUp(t)
	// As checkBases has the task go on when the gates fail on #7 merged into main, without a conflict.
	if _, err := c.store.DB().Exec(`UPDATE tasks SET reply = ? WHERE id = ?`, BaseBroke+" #7: the gates failed on it merged into main.", c.taskID); err != nil {
		t.Fatal(err)
	}
	next, _ := c.store.Add(store.Task{Source: c.src, Text: "Page the webhooks", State: store.Backlog, Start: store.Auto, After: []string{c.taskID}, WantsPR: true})
	auto := &queue.Autostart{Store: c.store, Agents: 1, Settings: func() config.Autostart { return config.Autostart{On: true} }}
	c.endedUnpushed(t)
	c.gone[7], c.closed7 = "merged", true
	if err := c.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.watcher.Settle(context.Background(), c.taskID) {
		t.Fatal("Settle closed as done a round that fixed what its base broke")
	}
	task := c.follow(t)
	want := "its pull request #7 was merged while its agent fixed what main broke in it: main may be broken now, and what the round did, on branch " +
		c.branch7 + ", is in no pull request"
	var r factory.Report
	json.Unmarshal(task.Report, &r)
	if task.State != store.NeedsHuman || task.Error != want || !r.NeedsHuman || r.Why != want || r.Unpushed != nil {
		t.Fatalf("the task is %s %q, report needs a person %v, why %q, unpushed %+v", task.State, task.Error, r.NeedsHuman, r.Why, r.Unpushed)
	}
	if task.Stopped == nil || task.Stopped.By != "kamar" || task.Stopped.Reason != want {
		t.Errorf("stopped = %+v", task.Stopped)
	}
	c.follow(t)
	n := 0
	for _, s := range *c.said {
		if strings.Contains(s, "may be broken, and the fix is in no pull request: task "+c.taskID+" waits for you") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("kamar said it %d times, not once: %q", n, *c.said)
	}
	if _, err := auto.Pass(time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.store.Get(next.ID); got.State != store.Backlog {
		t.Errorf("the task that goes after it, on a base that may be broken, is %s", got.State)
	}
	t.Logf("the task waits with: %s\nkamar said: %q", task.Error, *c.said)
}

// What the user asked to merge once its checks pass goes in only at the commit they saw, and with none of them in red.
func TestWhatTheUserAskedToMergeIsTheCommitTheySaw(t *testing.T) {
	const passed, runs, failed = `{"id":1,"name":"test","status":"completed","conclusion":"success"}`, `{"id":1,"name":"test","status":"in_progress"}`,
		`{"id":1,"name":"test","status":"completed","conclusion":"failure"}`
	for name, c := range map[string]struct {
		// saw is the commit they saw, and now the one GitHub has, when they are not the one kamar read.
		saw, now, checks string
		merges           int
		method           string
		moved            bool
		says             string
		// readied says kamar marked it ready to merge it: it is a draft again if it does not go in.
		readied bool
	}{
		"at the commit they saw":                  {checks: passed, merges: 1, says: "as asked, now that it was ready"},
		"while its checks run":                    {checks: runs, method: "squash"},
		"with another commit since":               {saw: "older", checks: passed, moved: true, says: "another commit came since"},
		"with another while its checks run":       {saw: "older", checks: runs, moved: true, says: "another commit came since"},
		"with another kamar has not read yet":     {now: "newer", checks: passed, moved: true, says: "another commit came since"},
		"with another, one kamar marked ready":    {saw: "older", checks: passed, moved: true, says: "another commit came since", readied: true},
		"with another it has yet to read, so too": {now: "newer", checks: passed, moved: true, says: "another commit came since", readied: true},
		"with a check that fails, so too":         {checks: failed, says: "test failed", readied: true},
		"while its checks run, so too":            {checks: runs, method: "squash", readied: true},
		"at one kamar has not read yet":           {saw: "newer", now: "newer", checks: passed, method: "squash"},
		"with a check that fails":                 {checks: failed, says: "test failed"},
		"with one that fails while another works": {checks: failed + "," + `{"id":2,"name":"lint","status":"in_progress"}`, says: "test failed"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			merges, drafted := 0, 0
			saw, now := cmp.Or(c.saw, w.head8), cmp.Or(c.now, w.head8)
			w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
				switch {
				case strings.HasSuffix(r.URL.Path, "/check-runs"):
					fmt.Fprintf(rw, `{"check_runs":[%s]}`, c.checks)
				case strings.HasSuffix(r.URL.Path, "/status"):
					fmt.Fprint(rw, `{"statuses":[]}`)
				case r.URL.Path == "/repos/acme/api/pulls/8" && r.Method == http.MethodGet:
					fmt.Fprintf(rw, `{"node_id":"N","state":"open","mergeable":true,"mergeable_state":"clean","head":{"sha":%q}}`, now)
				case r.URL.Path == "/graphql":
					if body, _ := io.ReadAll(r.Body); strings.Contains(string(body), "convertPullRequestToDraft") {
						drafted++
					}
					fmt.Fprint(rw, `{"data":{}}`)
				case r.URL.Path == "/repos/acme/api/pulls/8/merge":
					merges++
					fmt.Fprint(rw, `{"merged":true}`)
				default:
					return false
				}
				return true
			}
			if err := w.watcher.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
			var said []string
			w.watcher.Say = func(s string) { said = append(said, s) }
			w.store.SetFlag(AutoMerge("acme/api", 8), "squash")
			w.store.SetFlag(AskedAt("acme/api", 8), saw)
			if c.readied {
				w.store.SetFlag(Readied("acme/api", 8), "yes")
			}
			// Who hears of the merge does while the mark is still on, so that it is never seen as one that waits.
			var heard []string
			w.watcher.Merged = func(repo string, number int) {
				mark, _, _ := w.store.Flag(AutoMerge(repo, number))
				heard = append(heard, fmt.Sprintf("%s#%d %s", repo, number, mark))
			}
			if err := w.watcher.Follow(context.Background()); err != nil {
				t.Fatal(err)
			}
			readied, _, _ := w.store.Flag(Readied("acme/api", 8))
			if back := c.readied && c.method == ""; (drafted == 1) != back || drafted > 1 || (readied != "") != (c.readied && !back) {
				t.Errorf("made a draft %d times, and left as marked ready: %q", drafted, readied)
			}
			if len(heard) != c.merges || c.merges > 0 && heard[0] != "acme/api#8 squash" {
				t.Errorf("merged %d times, and it heard %q", c.merges, heard)
			}
			method, _, _ := w.store.Flag(AutoMerge("acme/api", 8))
			at, _, _ := w.store.Flag(AskedAt("acme/api", 8))
			if merges != c.merges || method != c.method || (at != "") != (c.moved || c.method != "") || !strings.Contains(strings.Join(said, "\n"), c.says) {
				t.Errorf("merged %d times, left to be merged as %q at %q, and said %q", merges, method, at, said)
			}
		})
	}
}

// What the user asked to merge and GitHub does not let in once its checks pass comes off, with why, and nothing of it is
// left half done.
// One GitHub blocks for checks it has yet to list goes on waiting, as those it has are of before it was ready.
func TestOneMarkedReadyWaitsForTheChecksGitHubHasYetToList(t *testing.T) {
	w := newWorld(t)
	drafts := 0
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			fmt.Fprint(rw, `{"check_runs":[{"id":1,"name":"lint","status":"completed","conclusion":"success","completed_at":"2026-01-01T00:00:00Z"}]}`)
		case strings.HasSuffix(r.URL.Path, "/status"):
			fmt.Fprint(rw, `{"statuses":[]}`)
		case r.URL.Path == "/repos/acme/api/pulls/8" && r.Method == http.MethodGet:
			fmt.Fprintf(rw, `{"node_id":"N","state":"open","draft":false,"mergeable":true,"mergeable_state":"blocked","head":{"sha":%q}}`, w.head8)
		case r.URL.Path == "/graphql":
			if body, _ := io.ReadAll(r.Body); strings.Contains(string(body), "convertPullRequestToDraft") {
				drafts++
			}
			fmt.Fprint(rw, `{"data":{}}`)
		default:
			return false
		}
		return true
	}
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.store.SetFlag(AutoMerge("acme/api", 8), "squash")
	w.store.SetFlag(AskedAt("acme/api", 8), w.head8)
	w.store.SetFlag(Readied("acme/api", 8), ReadiedAwaits)
	if err := w.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if method, _, _ := w.store.Flag(AutoMerge("acme/api", 8)); method != "squash" || drafts != 0 {
		t.Errorf("it is left as %q, and made a draft %d times", method, drafts)
	}
}

func TestWhatCannotGoInAsTheUserAskedStaysOutWithWhy(t *testing.T) {
	long, now := "2026-01-01T00:00:00Z", time.Now().UTC().Format(time.RFC3339)
	for name, c := range map[string]struct {
		state, review, refuses, ended string
		mergeable                     string
		draft, readied, stale         bool
		failed                        bool
		why                           string
		did                           []string
	}{
		"with conflicts since":                   {state: "dirty", mergeable: "false", why: StayedConflicts},
		"a draft with conflicts":                 {state: "draft", mergeable: "false", draft: true, why: StayedConflicts},
		"while GitHub works out its conflicts":   {state: "unknown", mergeable: "null"},
		"with a review GitHub asks for":          {state: "blocked", review: "REVIEW_REQUIRED", why: StayedReview},
		"a draft somebody asked changes of":      {state: "draft", draft: true, review: "CHANGES_REQUESTED", why: StayedReview},
		"behind its base":                        {state: "behind", why: StayedBehind},
		"blocked for something else":             {state: "blocked", why: StayedBlocked},
		"blocked as its checks have just ended":  {state: "blocked", ended: now},
		"stale on its base":                      {state: "clean", stale: true, why: StayedStale},
		"that GitHub refuses":                    {state: "clean", refuses: "Squash merges are not allowed", why: StayedBlocked, did: []string{"merge"}},
		"as another goes into its base":          {state: "clean", refuses: "Base branch was modified. Review and try the merge again.", did: []string{"merge"}},
		"a draft that can":                       {state: "draft", draft: true, did: []string{"ready"}},
		"one kamar marked ready, blocked":        {state: "blocked", readied: true, why: StayedBlocked, did: []string{"draft"}},
		"one kamar marked ready, with red after": {state: "clean", readied: true, failed: true, why: StayedChecks, did: []string{"draft"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			var did []string
			w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
				switch {
				case strings.HasSuffix(r.URL.Path, "/check-runs"):
					fmt.Fprintf(rw, `{"check_runs":[{"id":1,"name":"test","status":"completed","conclusion":%q,"completed_at":%q}]}`,
						map[bool]string{false: "success", true: "failure"}[c.failed], cmp.Or(c.ended, long))
				case strings.HasSuffix(r.URL.Path, "/status"):
					fmt.Fprint(rw, `{"statuses":[]}`)
				case r.URL.Path == "/repos/acme/api/pulls/8" && r.Method == http.MethodGet:
					fmt.Fprintf(rw, `{"node_id":"N","state":"open","draft":%t,"mergeable":%s,"mergeable_state":%q,"head":{"sha":%q}}`,
						c.draft, cmp.Or(c.mergeable, "true"), c.state, w.head8)
				case r.URL.Path == "/repos/acme/api/pulls/8/merge":
					did = append(did, "merge")
					rw.WriteHeader(http.StatusMethodNotAllowed)
					fmt.Fprintf(rw, `{"message":%q}`, c.refuses)
				case r.URL.Path == "/graphql":
					body, _ := io.ReadAll(r.Body)
					switch {
					case strings.Contains(string(body), "reviewDecision"):
						fmt.Fprintf(rw, `{"data":{"node":{"reviewDecision":%q}}}`, c.review)
						return true
					case strings.Contains(string(body), "convertPullRequestToDraft"):
						did = append(did, "draft")
					default:
						did = append(did, "ready")
					}
					fmt.Fprint(rw, `{"data":{}}`)
				default:
					return false
				}
				return true
			}
			if err := w.watcher.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
			var said []string
			w.watcher.Say = func(s string) { said = append(said, s) }
			w.store.SetFlag(AutoMerge("acme/api", 8), "squash")
			w.store.SetFlag(AskedAt("acme/api", 8), w.head8)
			if c.readied {
				w.store.SetFlag(Readied("acme/api", 8), "yes")
			}
			if c.stale {
				w.store.SetFlag(StaleChecks("acme/api", 8), w.head8)
			}
			if err := w.watcher.Follow(context.Background()); err != nil && !strings.Contains(err.Error(), "Base branch was modified") {
				t.Fatal(err)
			}
			method, _, _ := w.store.Flag(AutoMerge("acme/api", 8))
			at, _, _ := w.store.Flag(AskedAt("acme/api", 8))
			stayed, _, _ := w.store.Flag(Stayed("acme/api", 8))
			readied, _, _ := w.store.Flag(Readied("acme/api", 8))
			want, left := "", "squash"
			if c.why != "" {
				want, left = w.head8+" "+c.why, ""
			}
			if stayed != want || method != left || (at != "") != (c.why == "") || !slices.Equal(did, c.did) {
				t.Errorf("stayed out as %q, left to be merged as %q at %q, and GitHub was asked to %v; kamar said %q", stayed, method, at, did, said)
			}
			if (readied != "") != (c.draft && c.why == "") {
				t.Errorf("it says kamar marked it ready: %q", readied)
			}
			if c.why != "" && !strings.Contains(strings.Join(said, "\n"), "#8 is not merged as asked: ") {
				t.Errorf("kamar said %q", said)
			}
		})
	}
}
