package watch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// A merge that comes in while the computer runs the check, or before kamar reads how it went, is not taken for
// checked: the pull request waits to merge and is checked again against it.
func TestAMergeAfterTheCheckLeftToTheComputerIsCheckedApart(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	handler, _ := os.ReadFile(filepath.Join(m.src, "handler.go"))
	m.merge(t, 10, "Say what Handle answers", map[string]string{
		"handler.go": strings.Replace(string(handler), "// Handle answers a webhook.", "// Handle answers a webhook, once.", 1),
	})
	m.follow(t)
	if n := m.runOnDesk(t, t.TempDir()); n != 1 {
		t.Fatalf("the desk ran %d checks", n)
	}
	// #9 breaks #7, merged after the desk checked #7 against #10 and before kamar read it.
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.follow(t)
	if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); pending == "" {
		t.Errorf("#7 no longer waits for a check against #9")
	}
	m.follow(t)
	if m.merges != 0 {
		t.Fatalf("kamar merged #7, never checked against #9: %d times", m.merges)
	}
	c, ok, _ := m.store.MergeCheckOf(m.taskID)
	if !ok || c.Done {
		t.Fatalf("no check against #9 is left to the desk: %+v %v", c, ok)
	}
	if n := m.runOnDesk(t, t.TempDir()); n != 1 {
		t.Fatalf("the desk ran %d checks", n)
	}
	task := m.follow(t)
	if v, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); v != m.head7 {
		t.Errorf("#7's checks are not stale after #9: %q", v)
	}
	if task.State != store.Queued {
		t.Errorf("the task does not go on to bring #7 up to date: %s", task.State)
	}
	if m.merges != 0 {
		t.Errorf("kamar merged #7 broken: %d times", m.merges)
	}
	said := strings.Join(*m.said, "\n")
	for _, want := range []string{"acme/api#7 still passes its gates merged into main as it is now", "after #10\n",
		"acme/api#7's checks are stale: its gates fail on it merged into main"} {
		if !strings.Contains(said+"\n", want) {
			t.Errorf("kamar does not say %q:\n%s", want, said)
		}
	}
	t.Logf("kamar said:\n%s", said)
}

// A check left to a computer goes when the pull request is no longer open, or when the task runs again.
func TestACheckLeftToTheComputerGoesWhenItNoLongerMatters(t *testing.T) {
	for _, how := range []string{"merged", "closed", "task runs again"} {
		t.Run(how, func(t *testing.T) {
			m := newMovedWorldOn(t, "go vet ./...", desk)
			m.noServerCheck(t)
			m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
			m.follow(t)
			cs, _ := m.store.TakeMergeChecks(desk, "desk-device", 1)
			if len(cs) != 1 {
				t.Fatalf("the desk took %d checks", len(cs))
			}
			if how == "task runs again" {
				m.store.GoOnForKamar(m.taskID, "Kamar: the CI of your pull request #7 failed")
			} else {
				p, _ := m.store.GetPull("acme/api", 7)
				p.Pull.State = "closed"
				if how == "merged" {
					at := time.Now().UTC().Add(time.Hour)
					p.Pull.Merged = &at
				}
				if err := m.store.SavePull(p); err != nil {
					t.Fatal(err)
				}
			}
			m.follow(t)
			if c, ok, _ := m.store.MergeCheckOf(m.taskID); ok {
				t.Errorf("the check is still left to the desk: %+v", c)
			}
			if stop, _ := m.store.RenewMergeChecks("desk-device", []int64{cs[0].ID}); len(stop) != 1 {
				t.Errorf("the desk is not told to stop it: %v", stop)
			}
		})
	}
}

func TestACheckLeftToAComputerWithAnOldKamarSaysItWaitsForAnUpdate(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.store.SetFlag(store.OldWorker(desk), "v1.40.0")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.follow(t)
	m.follow(t)
	said := strings.Join(*m.said, "\n")
	want := "acme/api#7's check waits for kamar on desk to be updated: kamar v1.40.0 there runs no checks of pull requests"
	if n := strings.Count(said, want); n != 1 {
		t.Errorf("kamar says %d times %q:\n%s", n, want, said)
	}
}

// failOnDesk has the desk take the check left to it and say it could not run it.
func (m *movedWorld) failOnDesk(t *testing.T, why string) {
	t.Helper()
	cs, _ := m.store.TakeMergeChecks(desk, "desk-device", 1)
	if len(cs) != 1 {
		t.Fatalf("the desk took %d checks", len(cs))
	}
	if err := m.store.EndMergeCheck(cs[0].ID, "desk-device", nil, why); err != nil {
		t.Fatal(err)
	}
}

// A computer that cannot run the check again and again has it stop, with an alert in the Inbox, until the user tries
// it again; meanwhile the pull request waits to merge.
func TestACheckTheComputerCannotRunAgainAndAgainStopsWithAnAlert(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.connect(t, desk)
	m.noServerCheck(t)
	m.watcher.Streak = &store.Streak{Times: 2}
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	key := MergeCheckAlert("acme/api", 7)
	for i := range 2 {
		m.follow(t) // asks
		m.failOnDesk(t, "setup: npm ci: exit status 1")
		m.follow(t) // reads the failure
		if a, _ := m.store.AlertOf(key); (a != nil) != (i == 1) {
			t.Fatalf("after %d failures the alert is %+v", i+1, a)
		}
	}
	a, _ := m.store.AlertOf(key)
	if a.Kind != store.AlertMergeCheck || a.Name != "acme/api#7" || a.Repo != "acme/api" || a.Ref != m.taskID || a.Times != 2 || a.Fix != "retry" ||
		!strings.Contains(a.Why, "setup: npm ci: exit status 1") {
		t.Errorf("the alert = %+v", a)
	}
	// Stopped: no check is asked again, and #7 does not merge.
	m.follow(t)
	m.follow(t)
	if c, ok, _ := m.store.MergeCheckOf(m.taskID); ok {
		t.Errorf("a stopped check is asked again: %+v", c)
	}
	if m.merges != 0 {
		t.Errorf("kamar merged #7, never checked: %d times", m.merges)
	}
	if !strings.Contains(strings.Join(*m.said, "\n"), "failed 2 times in a row: kamar stops trying it, and it waits to merge, until you see to it in the Inbox") {
		t.Errorf("kamar does not say it stops:\n%s", strings.Join(*m.said, "\n"))
	}
	// The user tries it again: it is asked again, and runs.
	if _, err := m.store.ClearAlert(key); err != nil {
		t.Fatal(err)
	}
	m.follow(t)
	if n := m.runOnDesk(t, t.TempDir()); n != 1 {
		t.Fatalf("the desk ran %d checks once tried again", n)
	}
	if task := m.follow(t); task.State != store.Queued {
		t.Errorf("the task does not go on once the check ran: %s", task.State)
	}
	// Its pull request closed, the alert would go too.
	m.store.RaiseAlert(store.Alert{Key: key, Kind: store.AlertMergeCheck})
	p, _ := m.store.GetPull("acme/api", 7)
	p.Pull.State = "closed"
	m.store.SavePull(p)
	m.follow(t)
	if a, _ := m.store.AlertOf(key); a != nil {
		t.Errorf("the alert of a closed pull request stays: %+v", a)
	}
}

// connect has the computer called name known to kamar, as one paired that asked for work, on or off.
func (m *movedWorld) connect(t *testing.T, name string) {
	t.Helper()
	d, _, err := m.store.AddDevice(name + " (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.store.SetMachine(d.ID, name, 1); err != nil {
		t.Fatal(err)
	}
}

// A check left to a computer kamar does not know, as one renamed or removed, would wait forever: the Inbox says which
// pull request waits for which computer. One that is only off waits with no alert.
func TestACheckLeftToAComputerKamarDoesNotKnowSaysSoInTheInbox(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.noServerCheck(t)
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.follow(t)
	m.follow(t)
	key := NoComputerAlert("acme/api", 7)
	a, _ := m.store.AlertOf(key)
	if a == nil || a.Kind != store.AlertNoComputer || a.Name != "acme/api#7" || a.Machine != desk || a.Repo != "acme/api" || a.Fix != "computer" {
		t.Fatalf("the alert = %+v", a)
	}
	if !strings.Contains(a.Why, "acme/api#7 waits to be checked merged into main on desk") {
		t.Errorf("the alert does not say what waits for what: %q", a.Why)
	}
	if n := strings.Count(strings.Join(*m.said, "\n"), "kamar knows no computer called so"); n != 1 {
		t.Errorf("kamar says %d times it knows no such computer", n)
	}
	if m.merges != 0 {
		t.Errorf("kamar merged #7, never checked: %d times", m.merges)
	}
	// The desk connects again under its name, though off: the alert goes, and the check still waits for it.
	m.connect(t, desk)
	m.follow(t)
	if a, _ := m.store.AlertOf(key); a != nil {
		t.Errorf("the alert stays once the desk is known: %+v", a)
	}
	if c, ok, _ := m.store.MergeCheckOf(m.taskID); !ok || c.Done {
		t.Errorf("the check no longer waits for the desk: %+v %v", c, ok)
	}
}

func TestACheckLeftToAComputerThatIsOnlyOffRaisesNoAlert(t *testing.T) {
	m := newMovedWorldOn(t, "go vet ./...", desk)
	m.connect(t, desk)
	m.noServerCheck(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.follow(t)
	m.follow(t)
	if all, _ := m.store.Alerts(); len(all) != 0 {
		t.Errorf("a check waiting for a computer that is off raised %+v", all)
	}
}
