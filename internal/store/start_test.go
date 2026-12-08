package store

import "testing"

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
