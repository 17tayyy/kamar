package store

import (
	"slices"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

func TestATaskKeepsWhenItFirstRanHowLongItWorkedAndWhoHadItGoOn(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/code/api", Text: "x"})
	claimed, _, err := s.Claim()
	if err != nil || claimed.FirstStarted.IsZero() || !claimed.FirstStarted.Equal(claimed.Started) {
		t.Fatalf("Claim = %+v, %v", claimed, err)
	}
	// The run took ten minutes.
	if _, err := s.db.Exec(`UPDATE tasks SET started_at = ?, first_started_at = ? WHERE id = ?`,
		stamp(time.Now().Add(-10*time.Minute)), stamp(time.Now().Add(-10*time.Minute)), task.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(task.ID, Waiting, nil, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.Worked < 9*time.Minute || got.Worked > 11*time.Minute {
		t.Fatalf("worked %s after a run of ten minutes", got.Worked)
	}
	first := got.FirstStarted

	// Finishing a task that no longer runs, as publishing does, adds nothing.
	if err := s.Finish(task.ID, Waiting, nil, ""); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Get(task.ID); again.Worked != got.Worked {
		t.Errorf("worked %s after finishing a task that did not run, was %s", again.Worked, got.Worked)
	}

	if err := s.Answer(task.ID, "the new table"); err != nil {
		t.Fatal(err)
	}
	s.Claim()
	if err := s.Finish(task.ID, Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.GoOnForKamar(task.ID, "Kamar: the CI of your pull request #1 failed"); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(task.ID, "twice"); err == nil {
		t.Error("a queued task was answered")
	}
	got, _ = s.Get(task.ID)
	if !got.FirstStarted.Equal(first) {
		t.Errorf("first started %s, was %s", got.FirstStarted, first)
	}
	replies, err := s.Replies()
	if err != nil {
		t.Fatal(err)
	}
	r := replies[task.ID]
	if len(r) != 2 || r[0].After != Waiting || r[0].By != ByUser || r[1].After != Done || r[1].By != ByKamar || r[0].At.IsZero() {
		t.Errorf("replies = %+v", r)
	}
	if of, err := s.RepliesOf(task.ID); err != nil || !slices.Equal(of, r) {
		t.Errorf("RepliesOf = %+v, %v", of, err)
	}
}

func TestLapsingAndAbandoningCountTheRunTheyEnd(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "a", Text: "x", Machine: "pc"})
	s.ClaimFor("pc", "dev")
	ago := stamp(time.Now().Add(-time.Hour))
	s.db.Exec(`UPDATE tasks SET started_at = ?, lease = ? WHERE id = ?`, ago, ago, task.ID)
	if n, err := s.Lapse(time.Minute, "gone"); n != 1 || err != nil {
		t.Fatalf("Lapse = %d, %v", n, err)
	}
	if got, _ := s.Get(task.ID); got.Worked < 59*time.Minute || got.FirstStarted.IsZero() {
		t.Errorf("worked %s, first started %s", got.Worked, got.FirstStarted)
	}

	other, _ := s.Add(Task{Source: "a", Text: "y"})
	s.Claim()
	s.db.Exec(`UPDATE tasks SET started_at = ? WHERE id = ?`, ago, other.ID)
	if n, err := s.Abandon("stopped", func(int) bool { return false }); n != 1 || err != nil {
		t.Fatalf("Abandon = %d, %v", n, err)
	}
	if got, _ := s.Get(other.ID); got.Worked < 59*time.Minute {
		t.Errorf("worked %s", got.Worked)
	}
}

func TestMessagesAndMergesAreCountedByTask(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "a", Text: "x"})
	s.Claim()
	s.SayToTask(task.ID, "one")
	s.SayToTask(task.ID, "two")
	if n, err := s.MessageCounts(); err != nil || n[task.ID] != 2 {
		t.Errorf("MessageCounts = %v, %v", n, err)
	}
	at := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	s.SavePull(Pull{Repo: "acme/api", TaskID: task.ID, Pull: github.Pull{Number: 1, State: "closed", URL: "https://github.com/acme/api/pull/1", Merged: &at}})
	s.SavePull(Pull{Repo: "acme/api", Pull: github.Pull{Number: 2, State: "closed", URL: "https://github.com/acme/api/pull/2", Merged: &at}})
	s.SavePull(Pull{Repo: "acme/api", TaskID: "open1", Pull: github.Pull{Number: 3, State: "open", URL: "https://github.com/acme/api/pull/3"}})
	byTask, byURL, err := s.Merges()
	if err != nil || !byTask[task.ID].Equal(at) || len(byTask) != 1 || !byURL["https://github.com/acme/api/pull/2"].Equal(at) || len(byURL) != 2 {
		t.Errorf("Merges = %v, %v, %v", byTask, byURL, err)
	}
}

func TestHoldLeavesOnlyADoneTaskToTheUser(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/r", Text: "x"})
	if err := s.Hold(task.ID, "why"); err == nil {
		t.Error("a queued task was held")
	}
	s.Claim()
	s.Finish(task.ID, Done, nil, "")
	if err := s.Hold(task.ID, "its pull request still conflicts with main"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != NeedsHuman || got.Error != "its pull request still conflicts with main" || got.Finished.IsZero() {
		t.Errorf("held = %s %q %s", got.State, got.Error, got.Finished)
	}
	if err := s.GoOnForKamar(task.ID, "go on"); err != nil {
		t.Errorf("a held task cannot go on: %v", err)
	}
}
