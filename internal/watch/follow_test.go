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

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/store"
)

// conflictWorld is a world where another pull request, #9, merged into main first and changed retry.go, which #7, the
// task's, adds too: GitHub says of each open pull request what states has, and of #7's base the commit ghBase, main's
// head unless a test makes it older.
type conflictWorld struct {
	*world
	states  map[int]string
	baseSHA string
	ghBase  string
	said    *[]string
}

func newConflictWorld(t *testing.T) *conflictWorld {
	t.Helper()
	w := newWorld(t)
	c := &conflictWorld{world: w, states: map[int]string{7: "dirty", 8: "clean"}, said: &[]string{}}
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
			fmt.Fprintf(rw, `{"state":"open","draft":false,"merged":false,"mergeable":%s,"mergeable_state":%q,"head":{"sha":%q},"base":{"ref":"main","sha":%q}}`,
				mergeable, c.states[n], head, c.ghBase)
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
	for _, want := range []string{"Retry with backoff (#9)", "The files that conflict:\n- retry.go\n", "git fetch origin main, then git merge origin/main", "run your gates again", "keeping what both sides meant"} {
		if !strings.Contains(task.Reply, want) {
			t.Errorf("the task is not told %q:\n%s", want, task.Reply)
		}
	}
	if tries, _, _ := c.store.Flag("basefix:" + c.taskID); tries != "1 "+c.head7+" "+c.baseSHA {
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
	if tries, _, _ := c.store.Flag("basefix:" + c.taskID); tries != "2 "+c.head7+" "+c.baseSHA {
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
