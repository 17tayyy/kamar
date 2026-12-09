package watch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/store"
)

// desk is the computer the task of #7 ran on, in the tests of checks that run there.
const desk = "desk"

// runOnDesk has the desk, as its kamar worker would once it asks for work, take the checks left to it and run them
// with its own clone, then say how each went. It returns how many it ran.
func (m *movedWorld) runOnDesk(t *testing.T, data string) int {
	t.Helper()
	cs, err := m.store.TakeMergeChecks(desk, "desk-device", 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		var ask factory.MergeCheck
		if err := json.Unmarshal(c.Ask, &ask); err != nil {
			t.Fatal(err)
		}
		if ask.Token != "" || ask.Secrets != nil {
			t.Errorf("the store keeps the token or the secrets of the check: %+v", ask)
		}
		res, err := factory.Factory{Data: data}.CheckMerged(context.Background(), ask)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(res)
		if err := m.store.EndMergeCheck(c.ID, "desk-device", out, ""); err != nil {
			t.Fatal(err)
		}
	}
	return len(cs)
}

// noServerCheck has the test fail if kamar's server runs a check itself.
func (m *movedWorld) noServerCheck(t *testing.T) {
	m.watcher.checkMerge = func(context.Context, factory.MergeCheck) (factory.MergeChecked, error) {
		t.Errorf("kamar's server ran the check of a task that ran on %s", desk)
		return factory.MergeChecked{}, nil
	}
}

func TestTheCheckOfATaskThatRanOnAComputerRunsThereAndMarksItsChecksStale(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	tip := git(t, m.src, "rev-parse", "main")

	// The desk is off: the check waits for it, and #7 waits to merge.
	for range 2 {
		if task := m.follow(t); task.State != store.Done {
			t.Fatalf("the task goes on before its check ran: %s", task.State)
		}
	}
	c, ok, _ := m.store.MergeCheckOf(m.taskID)
	if !ok || c.Machine != desk || c.Done {
		t.Fatalf("the check is not left to the desk: %+v %v", c, ok)
	}
	if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); pending == "" {
		t.Errorf("#7 does not wait for its check")
	}
	if v, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); v != "" {
		t.Errorf("#7's checks are stale before its check ran: %q", v)
	}
	p, _ := m.store.GetPull("acme/api", 7)
	if v := Assess(m.store, m.repo, p); !slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "rechecking"}) {
		t.Errorf("automerge does not say #7's checks ran before #9: %+v", v)
	}
	if m.merges != 0 {
		t.Fatalf("kamar merged #7 while the desk was off: %d times", m.merges)
	}
	if n := strings.Count(strings.Join(*m.said, "\n"), "is to be checked merged into main as it is now on desk"); n != 1 {
		t.Errorf("kamar said %d times that the desk checks #7", n)
	}

	// The desk is back: it runs the check, and the next look reads how it went.
	if n := m.runOnDesk(t, t.TempDir()); n != 1 {
		t.Fatalf("the desk ran %d checks", n)
	}
	task := m.follow(t)
	if task.State != store.Queued || !strings.HasPrefix(task.Reply, BaseBroke+": #7, main, moved on to "+tip[:7]) {
		t.Fatalf("the task does not go on to bring #7 up to date: %s %q", task.State, task.Reply)
	}
	if !strings.Contains(task.Reply, "undefined: IsWithinQuota") {
		t.Errorf("the task is not told what failed on the desk:\n%s", task.Reply)
	}
	if v, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); v != m.head7 {
		t.Errorf("#7's checks are not stale: %q", v)
	}
	if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); pending != "" {
		t.Errorf("#7 still waits for its check: %q", pending)
	}
	if _, ok, _ := m.store.MergeCheckOf(m.taskID); ok {
		t.Errorf("the check read is still kept")
	}
	p, _ = m.store.GetPull("acme/api", 7)
	if v := Assess(m.store, m.repo, p); !slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "stale"}) {
		t.Errorf("automerge does not say #7's checks are stale: %+v", v)
	}
	if m.merges != 0 {
		t.Errorf("kamar merged #7 with its checks stale: %d times", m.merges)
	}
	said := strings.Join(*m.said, "\n")
	if !strings.Contains(said, "acme/api#7's checks are stale: its gates fail on it merged into main as it is now ("+tip[:7]+"), after #9") {
		t.Errorf("kamar does not say #7's checks are stale:\n%s", said)
	}
	t.Logf("kamar said:\n%s", said)
}

func TestACheckThatPassesOnTheComputerLetsThePullRequestMerge(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	handler, _ := os.ReadFile(filepath.Join(m.src, "handler.go"))
	m.merge(t, 10, "Say what Handle answers", map[string]string{
		"handler.go": strings.Replace(string(handler), "// Handle answers a webhook.", "// Handle answers a webhook, once.", 1),
	})

	m.follow(t)
	if m.merges != 0 {
		t.Fatalf("kamar merged #7 before the desk checked it: %d times", m.merges)
	}
	m.runOnDesk(t, t.TempDir())
	if task := m.follow(t); task.State != store.Done {
		t.Errorf("the task goes on: %s", task.State)
	}
	if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); pending != "" {
		t.Errorf("#7 still waits for its check: %q", pending)
	}
	m.follow(t)
	if m.merges != 1 {
		t.Errorf("#7, checked on the desk and passing, is not merged as asked: %d times", m.merges)
	}
	if !strings.Contains(strings.Join(*m.said, "\n"), "acme/api#7 still passes its gates merged into main") {
		t.Errorf("kamar does not say #7 passes:\n%s", strings.Join(*m.said, "\n"))
	}
}

func TestACheckThatRanOutOfMemoryOnTheComputerLeavesThePullRequestUnchecked(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.follow(t)
	cs, _ := m.store.TakeMergeChecks(desk, "desk-device", 1)
	if len(cs) != 1 {
		t.Fatalf("the desk took %d checks", len(cs))
	}
	res, _ := json.Marshal(factory.MergeChecked{Tip: git(t, m.src, "rev-parse", "main"),
		Gates: []gates.Outcome{{Gate: gates.Gate{Name: "vet", Command: "go vet ./..."}, ExitCode: 137, OutOfMemory: true}}})
	if err := m.store.EndMergeCheck(cs[0].ID, "desk-device", res, ""); err != nil {
		t.Fatal(err)
	}
	if task := m.follow(t); task.State != store.Done {
		t.Errorf("the task goes on for a check that did not fit: %s", task.State)
	}
	if v, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); v != "" {
		t.Errorf("#7's checks are stale: %q", v)
	}
	if !strings.Contains(strings.Join(*m.said, "\n"), "vet did not fit in the memory limit of the tasks' processes") {
		t.Errorf("kamar does not say it did not fit:\n%s", strings.Join(*m.said, "\n"))
	}
}

func TestACheckTheComputerCouldNotRunIsAskedAgain(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.follow(t)
	cs, _ := m.store.TakeMergeChecks(desk, "desk-device", 1)
	if len(cs) != 1 {
		t.Fatalf("the desk took %d checks", len(cs))
	}
	if err := m.store.EndMergeCheck(cs[0].ID, "desk-device", nil, "fetching: the network is down"); err != nil {
		t.Fatal(err)
	}
	m.follow(t)
	if !strings.Contains(strings.Join(*m.said, "\n"), "to try again: desk could not run it: fetching: the network is down") {
		t.Errorf("kamar does not say the check is tried again:\n%s", strings.Join(*m.said, "\n"))
	}
	if checked, _, _ := m.store.Flag(BasePending("acme/api", 7)); checked == "" {
		t.Errorf("#7 no longer waits for its check")
	}
	m.follow(t)
	if c, ok, _ := m.store.MergeCheckOf(m.taskID); !ok || c.Done || c.Worker != "" {
		t.Errorf("the check is not left to the desk again: %+v %v", c, ok)
	}
	if n := m.runOnDesk(t, t.TempDir()); n != 1 {
		t.Errorf("the desk ran %d checks", n)
	}
	if task := m.follow(t); task.State != store.Queued {
		t.Errorf("the task does not go on once the check ran: %s", task.State)
	}
}

func TestACheckThatEndedForAnotherHeadIsAskedAgain(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.follow(t)
	if n := m.runOnDesk(t, t.TempDir()); n != 1 {
		t.Fatalf("the desk ran %d checks", n)
	}
	// Meanwhile a round of fixCI pushed a new head.
	p, _ := m.store.GetPull("acme/api", 7)
	p.Pull.HeadSHA = strings.Repeat("e", 40)
	if err := m.store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	task := m.follow(t)
	if task.State != store.Done {
		t.Errorf("the task goes on for a check of a round that is no longer its: %s", task.State)
	}
	if v, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); v != "" {
		t.Errorf("#7's checks are stale for a check of before: %q", v)
	}
	if c, ok, _ := m.store.MergeCheckOf(m.taskID); !ok || c.Done {
		t.Errorf("no new check is left to the desk: %+v %v", c, ok)
	}
}

func TestTheCheckOfATaskThatRanOnTheServerStillRunsThere(t *testing.T) {
	m := newMovedWorld(t)
	ran := 0
	m.watcher.checkMerge = func(ctx context.Context, c factory.MergeCheck) (factory.MergeChecked, error) {
		ran++
		return m.watcher.Factory.CheckMerged(ctx, c)
	}
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	if task := m.follow(t); task.State != store.Queued {
		t.Errorf("the task does not go on: %s", task.State)
	}
	if ran != 1 {
		t.Errorf("kamar's server ran %d checks", ran)
	}
	if _, ok, _ := m.store.MergeCheckOf(m.taskID); ok {
		t.Errorf("the check is left to another computer")
	}
}
