package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestOnlyAutoAndManualStartAlone(t *testing.T) {
	for _, c := range []struct {
		start          Start
		manual, starts bool
	}{
		{Auto, false, true}, {Auto, true, true},
		{Manual, false, false}, {Manual, true, true}, {"", true, true},
		{Ask, false, false}, {Ask, true, false},
		{"unknown", true, false},
	} {
		if got := c.start.Alone(c.manual); got != c.starts {
			t.Errorf("%q with manual %v starts alone %v, want %v", c.start, c.manual, got, c.starts)
		}
	}
}

// TestATaskThatAsksIsAddedToTheBacklog has a task that waits for the user's OK added as queued: it goes to the
// backlog all the same, where only the user starts it.
func TestATaskThatAsksIsAddedToTheBacklog(t *testing.T) {
	s, err := Open(t.TempDir() + "/kamar.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, state := range []State{Queued, Running, ""} {
		task, err := s.Add(Task{Source: "/src", Text: "asks", State: state, Start: Ask})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Get(task.ID); got.State != Backlog || got.Start != Ask {
			t.Errorf("a task that asks, added as %q, is %s with start %s", state, got.State, got.Start)
		}
	}
}

func TestAQueuedTaskGoesBackToTheBacklogWithAllItHad(t *testing.T) {
	s, _ := open(t)
	laptop := computers(t, s, "laptop")["laptop"]
	first, _ := s.Add(Task{Source: "/src/acme", Text: "First", State: Backlog})
	for _, machine := range []string{"laptop", "", AnyMachine} {
		task, err := s.Add(Task{Source: "/src/acme", Text: "Second\n\nWith its why.", Issue: "ENG-1", Machine: machine, State: Backlog, Start: Auto,
			After: []string{first.ID}, WantsPR: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Begin(task.ID, machine); err != nil {
			t.Fatal(err)
		}
		want, _ := s.Get(task.ID)
		if err := s.BackToBacklog(task.ID); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(task.ID)
		backlog, _ := s.Backlog()
		if backlog[0].ID != task.ID {
			t.Errorf("the backlog starts with %s, not with %s", backlog[0].ID, task.ID)
		}
		want.State, want.Start, want.Position = Backlog, Manual, got.Position
		if !reflect.DeepEqual(got, want) {
			t.Errorf("on %q it went back as\n%+v, not as\n%+v", machine, got, want)
		}
		if next, ok, err := s.ClaimFor("laptop", laptop); ok || err != nil {
			t.Errorf("the computer still takes %s, %v", next.ID, err)
		}
	}
}

func TestATaskPutBackGoesAheadOfTheOpenIssuesToo(t *testing.T) {
	s, _ := open(t)
	_, err := s.Add(Task{Source: "/src", Text: "waits", State: Backlog})
	must(t, err)
	task, err := s.Add(Task{Source: "/src", Text: "back"})
	must(t, err)
	ownIssue(t, s, OwnIssue{Title: "urgent", Priority: 1})
	ownIssue(t, s, OwnIssue{Title: "high", Priority: 2})
	must(t, s.BackToBacklog(task.ID))
	if at, err := s.PlaceOf(task.ID); at != 0 || err != nil {
		t.Errorf("the task put back is at %d of %s, %v", at, waitingOrder(t, s), err)
	}
	must(t, s.Begin(task.ID, ServerMachine))
	must(t, s.Move("BLO-2", 0))
	must(t, s.BackToBacklog(task.ID))
	if got := waitingOrder(t, s); got != "back BLO-2 BLO-1 waits" {
		t.Errorf("put back again, they are %s", got)
	}
}

func TestOnlyAQueuedTaskThatNeverStartedGoesBackToTheBacklog(t *testing.T) {
	for name, c := range map[string]struct {
		to      func(s *Store, id string)
		started bool
		says    string
	}{
		"it runs":           {func(s *Store, id string) { s.Start(id) }, true, "has already started: to stop it, cancel it"},
		"a computer has it": {func(s *Store, _ string) { s.HandFor("laptop", "dev") }, true, "has already started"},
		"it goes on": {func(s *Store, id string) {
			s.Start(id)
			s.Finish(id, Waiting, nil, "")
			s.Answer(id, "Use the blue one")
		}, true, "has already started"},
		"it is done": {func(s *Store, id string) {
			s.Start(id)
			s.Finish(id, Done, nil, "")
		}, false, "is done: only a queued task"},
		"it is in the backlog": {func(s *Store, id string) { s.BackToBacklog(id) }, false, "is in the backlog already"},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := open(t)
			task, _ := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: "laptop"})
			c.to(s, task.ID)
			was, _ := s.Get(task.ID)
			err := s.BackToBacklog(task.ID)
			if err == nil || errors.Is(err, ErrStarted) != c.started || !strings.Contains(err.Error(), c.says) {
				t.Errorf("putting it back = %v", err)
			}
			if got, _ := s.Get(task.ID); !reflect.DeepEqual(got, was) {
				t.Errorf("refused, it changed to\n%+v, from\n%+v", got, was)
			}
		})
	}
	s, _ := open(t)
	if err := s.BackToBacklog("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a task kamar does not have = %v", err)
	}
}

// TestAWorkerAndTheUserAtOnceLeaveOneWinner has a computer ask for work as the user puts the task back: one of them
// gets it, and the other is told so.
func TestAWorkerAndTheUserAtOnceLeaveOneWinner(t *testing.T) {
	s, path := open(t)
	// The user's kamar is another process than the server's, on the same database.
	user, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	won := map[bool]int{}
	for i := range 60 {
		task, _ := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: "laptop"})
		begin, back := make(chan struct{}), make(chan error)
		go func() {
			<-begin
			back <- user.BackToBacklog(task.ID)
		}()
		// Half the times the user comes as the computer asks, and half right after it, for each to win some.
		if i%2 == 0 {
			close(begin)
		}
		_, claimed, err := s.ClaimFor("laptop", "dev")
		if err != nil {
			t.Fatal(err)
		}
		if i%2 != 0 {
			close(begin)
		}
		refused := <-back
		got, _ := s.Get(task.ID)
		switch {
		case claimed && errors.Is(refused, ErrStarted) && got.State == Running:
			s.Finish(task.ID, Done, nil, "")
		case !claimed && refused == nil && got.State == Backlog:
		default:
			t.Fatalf("claimed %v, put back %v, and the task is %s", claimed, refused, got.State)
		}
		won[claimed]++
	}
	t.Logf("the computer won %d times and the user %d", won[true], won[false])
}
