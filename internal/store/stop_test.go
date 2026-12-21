package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func stopOf(t *testing.T, s *Store, id string) Stop {
	t.Helper()
	got, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stopped == nil {
		t.Fatalf("task %s (%s) keeps no stop", id, got.State)
	}
	if time.Since(got.Stopped.At) > time.Minute || got.Stopped.At.After(time.Now().Add(time.Second)) {
		t.Errorf("task %s stopped at %s, not now", id, got.Stopped.At)
	}
	return *got.Stopped
}

func TestCancellingKeepsWhoWhenAndWhy(t *testing.T) {
	s, _ := open(t)
	queued, _ := s.Add(Task{Source: "a", Text: "queued"})
	if _, err := s.Cancel(queued.ID, Stop{By: StopByUser, Name: "phone", Reason: "  no longer needed  "}); err != nil {
		t.Fatal(err)
	}
	if got := stopOf(t, s, queued.ID); got.By != StopByUser || got.Name != "phone" || got.Reason != "no longer needed" {
		t.Errorf("a queued task cancelled from the phone keeps %+v", got)
	}

	backlog, _ := s.Add(Task{Source: "a", Text: "later", State: Backlog})
	if _, err := s.Cancel(backlog.ID, Stop{By: StopByCLI, Machine: "laptop", Reason: strings.Repeat("é", MaxStopReason+20)}); err != nil {
		t.Fatal(err)
	}
	if got := stopOf(t, s, backlog.ID); got.By != StopByCLI || got.Machine != "laptop" || len([]rune(got.Reason)) != MaxStopReason {
		t.Errorf("a backlog task cancelled from the command line keeps %+v", got)
	}

	running, _ := s.Add(Task{Source: "a", Text: "running"})
	s.Claim()
	if stopping, err := s.Cancel(running.ID, Stop{By: StopBySession, Name: "session-1", Machine: "desk", Reason: "wrong repo"}); err != nil || !stopping {
		t.Fatalf("Cancel = %v, %v", stopping, err)
	}
	if got := stopOf(t, s, running.ID); got.By != StopBySession || got.Name != "session-1" || got.Machine != "desk" || got.Reason != "wrong repo" {
		t.Errorf("a running task asked to stop by a session keeps %+v", got)
	}
	// Its run ends cancelled for it: who asked stays.
	if err := s.Finish(running.ID, Cancelled, nil, "stopped on request"); err != nil {
		t.Fatal(err)
	}
	if got := stopOf(t, s, running.ID); got.By != StopBySession || got.Reason != "wrong repo" {
		t.Errorf("once stopped, the task keeps %+v", got)
	}

	// Going on forgets the stop; ending done again keeps none.
	if err := s.Answer(running.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(running.ID); got.Stopped != nil {
		t.Errorf("a task that went on still says it was stopped: %+v", got.Stopped)
	}

	waits, _ := s.Add(Task{Source: "a", Text: "waits"})
	s.Claim()
	s.Finish(waits.ID, NeedsHuman, json.RawMessage(`{"Why":"the reviewer still finds problems after 2 rounds"}`), "")
	if err := s.Drop(waits.ID, Stop{By: StopByUser, Name: "laptop"}); err != nil {
		t.Fatal(err)
	}
	if got := stopOf(t, s, waits.ID); got.By != StopByUser || got.Name != "laptop" || got.Reason != "" {
		t.Errorf("a task dropped in its decision keeps %+v", got)
	}
}

func TestKamarKeepsWhyItStoppedATaskOnItsOwn(t *testing.T) {
	s, _ := open(t)
	run := func(text, machine string) Task {
		t.Helper()
		task, _ := s.Add(Task{Source: "a", Text: text, Machine: machine})
		if machine == "" {
			s.Claim()
		} else {
			s.ClaimFor(machine, "dev-"+machine)
		}
		return task
	}

	gates := run("gates", "")
	s.Finish(gates.ID, NeedsHuman, json.RawMessage(`{"Why":"the gates still fail after 3 rounds: lint, test"}`), "the gates still fail after 3 rounds: lint, test")
	if got := stopOf(t, s, gates.ID); got.By != StopByKamar || got.Name != PartGates || got.Reason != "the gates still fail after 3 rounds: lint, test" {
		t.Errorf("gates that still fail keep %+v", got)
	}

	reviewer := run("reviewer", "")
	s.Finish(reviewer.ID, NeedsHuman, json.RawMessage(`{"Why":"the reviewer still finds problems after 2 rounds: a.go:3 nil map"}`), "")
	if got := stopOf(t, s, reviewer.ID); got.By != StopByKamar || got.Name != PartReviewer || !strings.HasSuffix(got.Reason, "a.go:3 nil map") {
		t.Errorf("a reviewer that still finds problems keeps %+v", got)
	}

	agent := run("agent", "")
	s.Finish(agent.ID, NotDone, nil, "the agent stopped: error_max_turns, in round 2")
	if got := stopOf(t, s, agent.ID); got.Name != PartAgent {
		t.Errorf("an agent that stopped keeps %+v", got)
	}

	// A person asked to stop it, but it ended short on its own before its run heard: kamar's reason is the one.
	asked := run("asked", "")
	s.Cancel(asked.ID, Stop{By: StopByUser, Name: "phone"})
	s.Finish(asked.ID, NotDone, nil, "the agent left no changes")
	if got := stopOf(t, s, asked.ID); got.By != StopByKamar || got.Reason != "the agent left no changes" {
		t.Errorf("a task that ended short on its own before it stopped keeps %+v", got)
	}

	// Stopped twice before its agent started: kamar has it start anew only once.
	worker := run("worker", "desk")
	s.Finish(worker.ID, Cancelled, nil, "kamar worker was stopped on desk")
	s.ClaimFor("desk", "dev-desk")
	s.Finish(worker.ID, Cancelled, nil, "kamar worker was stopped on desk")
	if got := stopOf(t, s, worker.ID); got.By != StopByKamar || got.Name != PartWorker || got.Machine != "desk" || got.Reason != "kamar worker was stopped on desk" {
		t.Errorf("a task whose kamar worker was stopped keeps %+v", got)
	}

	restarted := run("restart", "")
	if n, err := s.Abandon("kamar stopped while it ran: it updated itself to v2", func(int) bool { return false }); err != nil || n != 1 {
		t.Fatalf("Abandon = %d, %v", n, err)
	}
	if got := stopOf(t, s, restarted.ID); got.By != StopByKamar || got.Name != PartRestart || got.Reason != "kamar stopped while it ran: it updated itself to v2" {
		t.Errorf("a task kamar left running as it updated keeps %+v", got)
	}

	held := run("held", "")
	s.Finish(held.ID, Done, nil, "")
	if got, _ := s.Get(held.ID); got.Stopped != nil {
		t.Errorf("a done task says it was stopped: %+v", got.Stopped)
	}
	why := "its pull request #91 still conflicts with main after kamar had its agent bring it up to date 2 times"
	if err := s.Hold(held.ID, why); err != nil {
		t.Fatal(err)
	}
	if got := stopOf(t, s, held.ID); got.By != StopByKamar || got.Name != PartPull || got.Reason != why {
		t.Errorf("a task kamar left to the user over its pull request keeps %+v", got)
	}
	// Publishing it again later does not change who stopped it.
	before := stopOf(t, s, held.ID)
	s.Finish(held.ID, NeedsHuman, nil, "")
	if got := stopOf(t, s, held.ID); got != before {
		t.Errorf("finishing a held task again made its stop %+v, not %+v", got, before)
	}
}

func TestATaskStoppedBeforeKamarKeptWhoHasNone(t *testing.T) {
	s, _ := open(t)
	old, _ := s.Add(Task{Source: "a", Text: "old"})
	s.db.Exec(`UPDATE tasks SET state = ?, finished_at = ? WHERE id = ?`, Cancelled, stamp(time.Now()), old.ID)
	if got, err := s.Get(old.ID); err != nil || got.Stopped != nil || got.State != Cancelled {
		t.Errorf("an old cancelled task = %+v, %v", got, err)
	}
}

func TestAFailedPublishingAfterKamarStoppedATaskBecomesItsReason(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "a", Text: "x"})
	s.Claim()
	why := "the reviewer still finds problems after 2 rounds: a.go:3 nil map"
	report := json.RawMessage(`{"Why":"` + why + `"}`)
	s.Finish(task.ID, NeedsHuman, report, why)
	first := stopOf(t, s, task.ID)
	// Finishing it again for the same reason keeps the stop as it was.
	s.Finish(task.ID, NeedsHuman, report, why)
	if got := stopOf(t, s, task.ID); got != first {
		t.Errorf("the same reason again made the stop %+v, not %+v", got, first)
	}
	failed := why + "; publishing: github: connect GitHub in kamar's settings"
	s.Finish(task.ID, NeedsHuman, report, failed)
	if got := stopOf(t, s, task.ID); got.By != StopByKamar || got.Name != PartPublish || got.Reason != failed {
		t.Errorf("after publishing failed the stop is %+v", got)
	}
}
