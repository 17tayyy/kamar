package queue

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// fakeNow is the time every pass of these tests reads: never the real clock.
var fakeNow = time.Date(2030, 3, 4, 10, 0, 0, 0, time.UTC)

func autostart(t *testing.T, set *config.Autostart) (*store.Store, *Autostart) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, &Autostart{Store: s, Agents: 1, Pause: plan.Limits{FiveHour: 0.9, SevenDay: 0.9},
		Settings: func() config.Autostart { return *set }}
}

func backlogTask(t *testing.T, s *store.Store, text string, start store.Start, after ...string) store.Task {
	t.Helper()
	task, err := s.Add(store.Task{Source: "/src", Text: text, State: store.Backlog, Start: start, After: after, WantsPR: true})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func stateOf(t *testing.T, s *store.Store, id string) store.Task {
	t.Helper()
	task, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func pass(t *testing.T, a *Autostart, at time.Time) Look {
	t.Helper()
	look, err := a.Pass(at)
	if err != nil {
		t.Fatal(err)
	}
	return look
}

// end has a task run and end as state, as a run would leave it.
func end(t *testing.T, s *store.Store, id string, state store.State) {
	t.Helper()
	if err := s.Begin(id, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(id); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(id, state, nil, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAutomaticTaskStartsOnlyWithTheSwitchOn(t *testing.T) {
	set := config.Autostart{}
	s, a := autostart(t, &set)
	task := backlogTask(t, s, "alone", store.Auto)
	look := pass(t, a, fakeNow)
	if got := stateOf(t, s, task.ID).State; got != store.Backlog {
		t.Fatalf("with the switch off the task is %s", got)
	}
	if look.Tasks[0].Waits != WaitsOff {
		t.Fatalf("it waits for %q, not for the switch", look.Tasks[0].Waits)
	}
	set.On = true
	pass(t, a, fakeNow.Add(5*time.Second))
	if got := stateOf(t, s, task.ID); got.State != store.Queued || got.Machine != "" {
		t.Fatalf("with the switch on the task is %s on %q", got.State, got.Machine)
	}
}

func TestManualTaskStartsOnlyWhenManualOnesArePulled(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	a.Agents = 4
	task := backlogTask(t, s, "by hand", store.Manual)
	for i := range 3 {
		pass(t, a, fakeNow.Add(time.Duration(i)*time.Minute))
	}
	if got := stateOf(t, s, task.ID).State; got != store.Backlog {
		t.Fatalf("a manual task started on its own: %s", got)
	}
	set.Manual = true
	pass(t, a, fakeNow.Add(time.Hour))
	if got := stateOf(t, s, task.ID).State; got != store.Queued {
		t.Fatalf("pulling the manual ones too, the task is %s", got)
	}
}

func TestTaskPutBackInTheBacklogDoesNotStartOnItsOwn(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	a.Agents = 4
	task := backlogTask(t, s, "queued by mistake", store.Auto)
	pass(t, a, fakeNow)
	if got := stateOf(t, s, task.ID).State; got != store.Queued {
		t.Fatalf("the automatic task is %s", got)
	}
	if err := s.BackToBacklog(task.ID); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		look := pass(t, a, fakeNow.Add(time.Duration(i+1)*time.Minute))
		if got := stateOf(t, s, task.ID); got.State != store.Backlog || got.Start != store.Manual || look.Tasks[0].Waits != WaitsManual {
			t.Fatalf("put back in the backlog, the task is %s, %s, and waits for %q", got.State, got.Start, look.Tasks[0].Waits)
		}
	}
	if _, ok, err := s.Claim(); ok || err != nil {
		t.Fatalf("the queue still gives it: %v %v", ok, err)
	}
}

func TestTaskAfterAnotherStartsOnceThatOneIsInMain(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	a.Agents = 2
	first := backlogTask(t, s, "first", store.Manual)
	second := backlogTask(t, s, "second", store.Auto, first.ID)
	look := pass(t, a, fakeNow)
	if got := stateOf(t, s, second.ID).State; got != store.Backlog || look.Tasks[1].Waits != WaitsAfter || !slices.Equal(look.Tasks[1].After, []string{first.ID}) {
		t.Fatalf("before the first ran the second is %s, waiting for %q after %v", got, look.Tasks[1].Waits, look.Tasks[1].After)
	}
	end(t, s, first.ID, store.Done)
	if err := s.SetPR(first.ID, 7, "https://github.com/acme/app/pull/7"); err != nil {
		t.Fatal(err)
	}
	pull := github.Pull{Number: 7, State: "open", URL: "https://github.com/acme/app/pull/7"}
	if err := s.SavePull(store.Pull{Repo: "acme/app", Pull: pull}); err != nil {
		t.Fatal(err)
	}
	pass(t, a, fakeNow.Add(time.Minute))
	if got := stateOf(t, s, second.ID).State; got != store.Backlog {
		t.Fatalf("with the first's pull request open the second is %s", got)
	}
	merged := fakeNow.Add(2 * time.Minute)
	pull.State, pull.Merged = "closed", &merged
	if err := s.SavePull(store.Pull{Repo: "acme/app", Pull: pull}); err != nil {
		t.Fatal(err)
	}
	pass(t, a, fakeNow.Add(3*time.Minute))
	if got := stateOf(t, s, second.ID).State; got != store.Queued {
		t.Fatalf("with the first in main the second is %s", got)
	}
}

func TestTaskAfterOneDoneWithoutPullRequestStarts(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	first, err := s.Add(store.Task{Source: "/src", Text: "no pr", State: store.Backlog})
	if err != nil {
		t.Fatal(err)
	}
	second := backlogTask(t, s, "second", store.Auto, first.ID)
	end(t, s, first.ID, store.Done)
	pass(t, a, fakeNow)
	if got := stateOf(t, s, second.ID).State; got != store.Queued {
		t.Fatalf("after a task done that wanted no pull request the second is %s", got)
	}
}

func TestTaskAfterAReportStartsOnceTheReportIsDone(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	report, err := s.Add(store.Task{Source: "/src", Text: "compare them", ReportOnly: true, State: store.Backlog})
	if err != nil {
		t.Fatal(err)
	}
	second := backlogTask(t, s, "second", store.Auto, report.ID)
	pass(t, a, fakeNow)
	if got := stateOf(t, s, second.ID).State; got != store.Backlog {
		t.Fatalf("before the report is done the second is %s", got)
	}
	end(t, s, report.ID, store.Done)
	pass(t, a, fakeNow.Add(time.Minute))
	if got := stateOf(t, s, second.ID).State; got != store.Queued {
		t.Fatalf("after the report is done the second is %s", got)
	}
}

func TestTaskAfterOneCancelledGoesBackToManualAndTells(t *testing.T) {
	for _, state := range []store.State{store.Cancelled, store.Failed, store.NotDone} {
		t.Run(string(state), func(t *testing.T) {
			set := config.Autostart{On: true}
			s, a := autostart(t, &set)
			first := backlogTask(t, s, "first", store.Manual)
			second := backlogTask(t, s, "second", store.Auto, first.ID)
			end(t, s, first.ID, state)
			look := pass(t, a, fakeNow)
			got := stateOf(t, s, second.ID)
			if got.State != store.Backlog || got.Start != store.Manual || look.Tasks[0].Waits != WaitsFailed {
				t.Fatalf("after the first ended %s the second is %s, %s, waiting for %q", state, got.State, got.Start, look.Tasks[0].Waits)
			}
			if got.Demoted == nil || got.Demoted.After != first.ID || got.Demoted.State != state || !got.Demoted.At.Equal(fakeNow) {
				t.Fatalf("the second does not say why it went back to manual: %+v", got.Demoted)
			}
			told, err := s.DemotedSince(fakeNow.Add(-time.Minute))
			if err != nil || len(told) != 1 || told[0].ID != second.ID {
				t.Fatalf("the inbox and the notifications do not hear of it: %v %v", told, err)
			}
			pass(t, a, fakeNow.Add(time.Minute))
			if again := stateOf(t, s, second.ID); !again.Demoted.At.Equal(fakeNow) {
				t.Fatalf("a second pass demoted it again: %+v", again.Demoted)
			}
		})
	}
}

func TestTaskWaitsForASlotAndStartsOnceThereIsOne(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	busy, err := s.Add(store.Task{Source: "/src", Text: "running"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(busy.ID); err != nil {
		t.Fatal(err)
	}
	task := backlogTask(t, s, "next", store.Auto)
	look := pass(t, a, fakeNow)
	if got := stateOf(t, s, task.ID).State; got != store.Backlog || look.Tasks[0].Waits != WaitsSlot {
		t.Fatalf("with the server's one slot taken the task is %s, waiting for %q", got, look.Tasks[0].Waits)
	}
	if err := s.Finish(busy.ID, store.Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	pass(t, a, fakeNow.Add(5*time.Second))
	if got := stateOf(t, s, task.ID).State; got != store.Queued {
		t.Fatalf("with the slot free the task is %s", got)
	}
}

func TestTaskForAComputerUsesItsSlotsOrTheFallback(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	a.Agents = 0
	d, _, err := s.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	ms, err := s.Machines()
	if err != nil || len(ms) != 1 {
		t.Fatal(ms, err)
	}
	seen := ms[0].Seen
	one, err := s.Add(store.Task{Source: "/src", Text: "one", State: store.Backlog, Start: store.Auto, Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.Add(store.Task{Source: "/src", Text: "two", State: store.Backlog, Start: store.Auto, Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	look := pass(t, a, seen.Add(time.Second))
	if stateOf(t, s, one.ID).State != store.Queued || stateOf(t, s, two.ID).State != store.Backlog || look.Tasks[1].Waits != WaitsSlot {
		t.Fatalf("with one slot on the computer: %+v", look.Tasks)
	}
	off := seen.Add(store.MachineGone + time.Second)
	look = pass(t, a, off)
	if stateOf(t, s, two.ID).State != store.Backlog || look.Tasks[0].Waits != WaitsMachine {
		t.Fatalf("with the computer off and no fallback: %+v", look.Tasks)
	}
	set.Fallback = config.FallbackServer
	a.Agents = 1
	pass(t, a, off.Add(time.Second))
	if got := stateOf(t, s, two.ID); got.State != store.Queued || got.Machine != "" {
		t.Fatalf("with the computer off the task goes to the server: %s on %q", got.State, got.Machine)
	}
}

func TestTaskWaitsForThePlanAndStartsOnceItStartsOver(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	reset := fakeNow.Add(2 * time.Hour)
	if err := s.SetUsageAt(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.95, ResetsAt: reset}}, fakeNow); err != nil {
		t.Fatal(err)
	}
	task := backlogTask(t, s, "later", store.Auto)
	look := pass(t, a, fakeNow)
	if stateOf(t, s, task.ID).State != store.Backlog || look.Tasks[0].Waits != WaitsPlan || !look.Tasks[0].Until.Equal(reset) {
		t.Fatalf("with the plan above its threshold: %+v", look.Tasks[0])
	}
	pass(t, a, reset.Add(-time.Second))
	if got := stateOf(t, s, task.ID).State; got != store.Backlog {
		t.Fatalf("a second before the window starts over the task is %s", got)
	}
	pass(t, a, reset.Add(time.Second))
	if got := stateOf(t, s, task.ID).State; got != store.Queued {
		t.Fatalf("once the window started over the task is %s", got)
	}
}

func TestBacklogOrderSaysWhichStartsFirst(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	first := backlogTask(t, s, "first", store.Auto)
	second := backlogTask(t, s, "second", store.Auto)
	third := backlogTask(t, s, "third", store.Auto)
	if err := s.Move(third.ID, 0); err != nil {
		t.Fatal(err)
	}
	pass(t, a, fakeNow)
	if stateOf(t, s, third.ID).State != store.Queued || stateOf(t, s, first.ID).State != store.Backlog {
		t.Fatal("the task moved to the top of the backlog did not start first")
	}
	end(t, s, first.ID, store.Done)
	if err := s.Start(third.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(third.ID, store.Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(second.ID, 5); err != nil {
		t.Fatal(err)
	}
	pass(t, a, fakeNow.Add(time.Minute))
	if got := stateOf(t, s, second.ID).State; got != store.Queued {
		t.Fatalf("the last of the backlog, alone in it, is %s", got)
	}
}

func TestBacklogOrderIsCreationByDefault(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	var ids []string
	for _, text := range []string{"a", "b", "c"} {
		ids = append(ids, backlogTask(t, s, text, store.Auto).ID)
	}
	pass(t, a, fakeNow)
	if stateOf(t, s, ids[0]).State != store.Queued || stateOf(t, s, ids[1]).State != store.Backlog || stateOf(t, s, ids[2]).State != store.Backlog {
		t.Fatal("the oldest task of the backlog did not start first")
	}
}

func TestAfterRefusesLoops(t *testing.T) {
	set := config.Autostart{}
	s, _ := autostart(t, &set)
	a := backlogTask(t, s, "a", store.Auto)
	b := backlogTask(t, s, "b", store.Auto, a.ID)
	c := backlogTask(t, s, "c", store.Auto, b.ID)
	if err := s.SetStart(a.ID, store.Auto, []string{c.ID}); err == nil {
		t.Fatal("a task went after one that goes after it")
	}
	if err := s.SetStart(a.ID, store.Auto, []string{a.ID}); err == nil {
		t.Fatal("a task went after itself")
	}
	if err := s.SetStart(c.ID, store.Manual, []string{a.ID[:5]}); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, s, c.ID); got.Start != store.Manual || !slices.Equal(got.After, []string{a.ID}) {
		t.Fatalf("after changing how it starts: %s after %v", got.Start, got.After)
	}
}

func TestTaskWithoutAComputerGoesWhereTheSettingsSay(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	d, _, err := s.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	ms, err := s.Machines()
	if err != nil || len(ms) != 1 {
		t.Fatal(ms, err)
	}
	a.Machine = func() string { return "desk" }
	task := backlogTask(t, s, "anywhere", store.Auto)
	pass(t, a, ms[0].Seen.Add(time.Second))
	if got := stateOf(t, s, task.ID); got.State != store.Queued || got.Machine != "desk" {
		t.Fatalf("a task with no computer, with the settings saying desk: %s on %q", got.State, got.Machine)
	}
}

func TestTaskForAComputerThatUpdatesWaitsForIt(t *testing.T) {
	set := config.Autostart{On: true, Fallback: config.FallbackServer}
	s, a := autostart(t, &set)
	a.Agents = 1
	d, _, err := s.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMachine(d.ID, "desk", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetUpdating(d.ID, true); err != nil {
		t.Fatal(err)
	}
	ms, _ := s.Machines()
	seen := ms[0].Seen
	task, err := s.Add(store.Task{Source: "/src", Text: "one", State: store.Backlog, Start: store.Auto, Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	// While it updates, it is neither off nor a reason to go to the server, also while its kamar restarts.
	for _, at := range []time.Time{seen.Add(time.Second), seen.Add(store.MachineGone + time.Second)} {
		look := pass(t, a, at)
		if got := stateOf(t, s, task.ID); got.State != store.Backlog || look.Tasks[0].Waits != WaitsUpdate || look.Tasks[0].Machine != "desk" {
			t.Fatalf("with the computer updating, at %s: %s, %+v", at.Sub(seen), got.State, look.Tasks)
		}
		if look.Slots[1].Machine != "desk" || !look.Slots[1].Updating || !look.Slots[1].Online {
			t.Fatalf("the computer's slots: %+v", look.Slots)
		}
	}
	// Gone for long, it is off, and the fallback takes its task.
	pass(t, a, seen.Add(store.UpdateGone+time.Second))
	if got := stateOf(t, s, task.ID); got.State != store.Queued || got.Machine != "" {
		t.Fatalf("with the computer gone: %s on %q", got.State, got.Machine)
	}
	// Back and updated, it takes the next one.
	two, _ := s.Add(store.Task{Source: "/src", Text: "two", State: store.Backlog, Start: store.Auto, Machine: "desk"})
	s.SetUpdating(d.ID, false)
	s.SetMachine(d.ID, "desk", 2)
	ms, _ = s.Machines()
	pass(t, a, ms[0].Seen.Add(time.Second))
	if got := stateOf(t, s, two.ID); got.State != store.Queued || got.Machine != "desk" {
		t.Errorf("once updated: %s on %q", got.State, got.Machine)
	}
}

func TestAComputerOnlyForSessionsIsNoPlaceForATask(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	d, _, _ := s.AddDevice("laptop (worker)")
	s.SetMachine(d.ID, "laptop", 0)
	ms, _ := s.Machines()
	task, _ := s.Add(store.Task{Source: "/src", Text: "one", State: store.Backlog, Start: store.Auto, Machine: "laptop"})
	look := pass(t, a, ms[0].Seen.Add(time.Second))
	if got := stateOf(t, s, task.ID); got.State != store.Backlog || look.Tasks[0].Waits != WaitsMachine || len(look.Slots) != 1 {
		t.Errorf("a task for a computer only for sessions: %s, %+v, %+v", got.State, look.Tasks, look.Slots)
	}
}

func TestStartsAloneOnlyWhatTheFactoryWillStart(t *testing.T) {
	set := config.Autostart{}
	s, a := autostart(t, &set)
	manual := backlogTask(t, s, "manual", store.Manual)
	afterManual := backlogTask(t, s, "auto after a manual one", store.Auto, manual.ID)
	auto := backlogTask(t, s, "auto", store.Auto)
	afterAuto := backlogTask(t, s, "auto after an auto one", store.Auto, auto.ID)
	running := backlogTask(t, s, "running", store.Manual)
	if err := s.Begin(running.ID, ""); err != nil {
		t.Fatal(err)
	}
	afterRunning := backlogTask(t, s, "auto after a queued one", store.Auto, running.ID)
	ask, err := s.Add(store.Task{Source: "/src", Text: "asks", State: store.Backlog, Start: store.Ask})
	if err != nil {
		t.Fatal(err)
	}
	failed := backlogTask(t, s, "failed", store.Manual)
	end(t, s, failed.ID, store.Failed)
	afterFailed := backlogTask(t, s, "manual after a failed one", store.Manual, failed.ID)
	stuck := backlogTask(t, s, "stuck", store.Manual)
	end(t, s, stuck.ID, store.NeedsHuman)
	afterStuck := backlogTask(t, s, "auto after one that needs a person", store.Auto, stuck.ID)
	asking := backlogTask(t, s, "asking", store.Manual)
	end(t, s, asking.ID, store.Waiting)
	afterAsking := backlogTask(t, s, "auto after one that waits for an answer", store.Auto, asking.ID)
	open := backlogTask(t, s, "open", store.Manual)
	end(t, s, open.ID, store.Done)
	if err := s.SetPR(open.ID, 8, "https://github.com/acme/app/pull/8"); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePull(store.Pull{Repo: "acme/app", Pull: github.Pull{Number: 8, State: "open", URL: "https://github.com/acme/app/pull/8"}}); err != nil {
		t.Fatal(err)
	}
	afterOpen := backlogTask(t, s, "auto after one whose pull request waits", store.Auto, open.ID)
	starts := func() map[string]bool {
		got := map[string]bool{}
		for _, task := range []store.Task{manual, afterManual, auto, afterAuto, afterRunning, ask, afterFailed, afterStuck, afterAsking, afterOpen} {
			got[task.Text] = a.StartsAlone(stateOf(t, s, task.ID))
		}
		return got
	}
	for text, alone := range starts() {
		if alone {
			t.Errorf("with the switch off, %q starts alone", text)
		}
	}
	set.On = true
	want := map[string]bool{"manual": false, "auto after a manual one": false, "auto": true, "auto after an auto one": true,
		"auto after a queued one": true, "asks": false, "manual after a failed one": false,
		"auto after one that needs a person": false, "auto after one that waits for an answer": true,
		"auto after one whose pull request waits": false}
	for text, alone := range starts() {
		if alone != want[text] {
			t.Errorf("with the switch on, %q starts alone: %v", text, alone)
		}
	}
	set.Manual = true
	want["manual"], want["auto after a manual one"] = true, true
	for text, alone := range starts() {
		if alone != want[text] {
			t.Errorf("taking manual tasks too, %q starts alone: %v", text, alone)
		}
	}
}

// TestAskTaskNeverStartsAlone has a task that waits for the user's OK go through every way the factory starts a task
// on its own, with every switch on and room for it: none starts it, and it says it waits for the OK.
func TestAskTaskNeverStartsAlone(t *testing.T) {
	set := config.Autostart{On: true, Manual: true, Linear: true}
	s, a := autostart(t, &set)
	a.Agents = 4
	ask, err := s.Add(store.Task{Source: "/src", Text: "asks", State: store.Backlog, Start: store.Ask})
	if err != nil {
		t.Fatal(err)
	}
	auto := backlogTask(t, s, "auto", store.Auto)
	end(t, s, auto.ID, store.Done)
	afterDone, err := s.Add(store.Task{Source: "/src", Text: "asks after one in", State: store.Backlog, Start: store.Ask, After: []string{auto.ID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range []store.Task{ask, afterDone} {
		if a.StartsAlone(stateOf(t, s, task.ID)) {
			t.Errorf("%q starts alone", task.Text)
		}
	}
	look, err := a.Look(fakeNow)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		look = pass(t, a, fakeNow.Add(time.Duration(i)*time.Minute))
	}
	for _, task := range []store.Task{ask, afterDone} {
		if got := stateOf(t, s, task.ID).State; got != store.Backlog {
			t.Errorf("%q started on its own: %s", task.Text, got)
		}
		i := slices.IndexFunc(look.Tasks, func(o Outlook) bool { return o.Task == task.ID })
		if i < 0 || look.Tasks[i].Now || look.Tasks[i].Waits != WaitsOK {
			t.Errorf("%q is not waiting for the OK: %+v", task.Text, look.Tasks)
		}
	}
}

func TestTaskForAnyComputerStartsWhenOneThatTakesItHasRoom(t *testing.T) {
	set := config.Autostart{On: true}
	s, a := autostart(t, &set)
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := s.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetMachineRepos("laptop", []string{"/other"}); err != nil {
		t.Fatal(err)
	}
	add := func(machine string) store.Task {
		task, err := s.Add(store.Task{Source: "/src", Text: "any", State: store.Backlog, Start: store.Auto, Machine: machine})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	first, second, refused := add(store.AnyMachine), add(store.AnyMachine), add("laptop")
	now := time.Now()
	look := pass(t, a, now)
	if got := stateOf(t, s, first.ID); got.State != store.Queued || got.Machine != store.AnyMachine {
		t.Errorf("with the desk free, the first is %s on %q", got.State, got.Machine)
	}
	if got := look.Tasks[1]; got.Task != second.ID || got.Waits != WaitsSlot || got.Machine != store.AnyMachine {
		t.Errorf("with the only one that takes it taken, the second waits for %q on %q", got.Waits, got.Machine)
	}
	if got := look.Tasks[2]; got.Task != refused.ID || got.Waits != WaitsRepo {
		t.Errorf("one for a computer that does not take its repository waits for %q", got.Waits)
	}
	// Put on the server by hand, it starts there, wherever the settings send the rest.
	a.Machine = func() string { return "laptop" }
	if _, err := s.ChangeMachine(second.ID, ""); err != nil {
		t.Fatal(err)
	}
	pass(t, a, now)
	if got := stateOf(t, s, second.ID); got.State != store.Queued || got.Machine != "" {
		t.Errorf("put on the server by hand, it is %s on %q", got.State, got.Machine)
	}
}

func TestATaskThatStartsOnItsOwnSaysTheOtherWorkOnItsFiles(t *testing.T) {
	s, a := autostart(t, &config.Autostart{On: true})
	var said []string
	a.Say = func(line string) { said = append(said, line) }
	a.Overlaps = func(id string) []factory.Overlap {
		if stateOf(t, s, id).Text == "Tidy apart.go" {
			return nil
		}
		return []factory.Overlap{{Pull: 7, Title: "Pager", Files: []string{"pager.go"}}}
	}
	a.Agents = 2
	warned, quiet := backlogTask(t, s, "Rework pager.go", store.Auto), backlogTask(t, s, "Tidy apart.go", store.Auto)
	pass(t, a, fakeNow)
	want := []string{warned.ID + " starts on its own on kamar's server: Rework pager.go; other work touches the files it names or changed already: #7 Pager: pager.go",
		quiet.ID + " starts on its own on kamar's server: Tidy apart.go"}
	if !slices.Equal(said, want) {
		t.Errorf("it said %q, want %q", said, want)
	}
}

func TestTaskForAPausedComputerWaitsForItAndGoesToNoFallback(t *testing.T) {
	set := config.Autostart{On: true, Fallback: config.FallbackServer}
	s, a := autostart(t, &set)
	a.Agents = 1
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := s.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
	}
	ms, _ := s.Machines()
	seen := ms[0].Seen
	if _, err := s.PauseMachine("desk", store.MachinePause{}); err != nil {
		t.Fatal(err)
	}
	add := func(text, machine string) store.Task {
		task, err := s.Add(store.Task{Source: "/src", Text: text, State: store.Backlog, Start: store.Auto, Machine: machine})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	own := add("own", "desk")
	// On, and off, as when the user pauses it and shuts it down.
	for _, at := range []time.Time{seen.Add(time.Second), seen.Add(time.Hour)} {
		look := pass(t, a, at)
		if got := stateOf(t, s, own.ID); got.State != store.Backlog || look.Tasks[0].Waits != WaitsResume || look.Tasks[0].Machine != "desk" {
			t.Fatalf("with the computer paused, %s after: %s, %+v", at.Sub(seen), got.State, look.Tasks)
		}
		if look.Slots[1].Machine != "desk" || !look.Slots[1].Paused || look.Slots[2].Paused {
			t.Fatalf("the slots: %+v", look.Slots)
		}
	}
	// Nor is a paused one the fallback of another that is off.
	set.Fallback = "desk"
	if where, ok := a.where("laptop", "desk", map[string]bool{"desk": true}, map[string]bool{"desk": true}); where != "laptop" || ok {
		t.Errorf("a task of the laptop, off, goes to %q, %v", where, ok)
	}
	anyone := add("any", store.AnyMachine)
	pass(t, a, seen.Add(time.Second))
	if got := stateOf(t, s, anyone.ID); got.State != store.Queued {
		t.Errorf("a task of any computer, with the laptop free, is %s", got.State)
	}
	if _, err := s.Cancel(anyone.ID, store.Stop{By: store.StopByUser}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResumeMachine("desk"); err != nil {
		t.Fatal(err)
	}
	pass(t, a, seen.Add(time.Second))
	if got := stateOf(t, s, own.ID); got.State != store.Queued || got.Machine != "desk" {
		t.Errorf("once resumed: %s on %q", got.State, got.Machine)
	}
}

func TestTaskForAnyComputerSaysWhyNoneCanTakeIt(t *testing.T) {
	for _, c := range []struct {
		name string
		// desk and laptop are how each is, off if it says nothing else: on, paused or updating, and whether it takes only
		// another repository.
		desk, laptop, want string
	}{
		{"all off", "off", "off", WaitsMachine},
		{"all paused", "paused", "paused", WaitsResume},
		{"all updating", "updating", "updating", WaitsUpdate},
		{"one paused and one off", "off", "paused", WaitsResume},
		{"one updating and one off", "updating", "off", WaitsUpdate},
		{"one updating and one paused", "paused", "updating", WaitsUpdate},
		{"one that updates and stays paused, and one off", "paused updating", "off", WaitsUpdate},
		{"all on, and none takes the repository", "on other", "on other", WaitsRepo},
		{"one on that does not take it, and one off", "off", "on other", WaitsRepo},
		{"one on that does not take it, and one paused", "paused", "on other", WaitsRepo},
		{"one on that does not take it, and one updating", "updating", "on other", WaitsUpdate},
		{"one updating that does not take it, and one off", "off", "updating other", WaitsRepo},
		{"one paused that does not take it, and one off", "off", "paused other", WaitsResume},
		{"all off, and one does not take it", "off", "off other", WaitsMachine},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a := autostart(t, &config.Autostart{On: true})
			// Late enough for one that only stopped asking to be off, and not for one that updates.
			now := time.Now().Add(store.MachineGone + time.Second)
			for name, is := range map[string]string{"desk": c.desk, "laptop": c.laptop} {
				d, _, err := s.AddDevice(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.SetMachine(d.ID, name, 1); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(is, "paused") {
					if _, err := s.PauseMachine(name, store.MachinePause{}); err != nil {
						t.Fatal(err)
					}
				}
				if strings.Contains(is, "updating") {
					if _, err := s.SetUpdating(d.ID, true); err != nil {
						t.Fatal(err)
					}
				}
				if strings.Contains(is, "other") {
					if err := s.SetMachineRepos(name, []string{"/other"}); err != nil {
						t.Fatal(err)
					}
				}
				if strings.HasPrefix(is, "on") {
					if _, err := s.DB().Exec(`UPDATE devices SET asked_at = ? WHERE id = ?`, now.UTC().Format(time.RFC3339), d.ID); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := s.Add(store.Task{Source: "/src", Text: "any", State: store.Backlog, Start: store.Auto, Machine: store.AnyMachine}); err != nil {
				t.Fatal(err)
			}
			look := pass(t, a, now)
			if got := look.Tasks[0]; got.Now || got.Waits != c.want || got.Machine != store.AnyMachine {
				t.Errorf("it waits for %q on %q, not for %q", got.Waits, got.Machine, c.want)
			}
		})
	}
}
