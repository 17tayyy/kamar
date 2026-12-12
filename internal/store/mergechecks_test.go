package store

import (
	"errors"
	"testing"
	"time"
)

func TestACheckLeftToAComputerIsHandedToItAloneAndSettledByWhoTookIt(t *testing.T) {
	s, _ := open(t)
	upTo := time.Date(2026, 12, 9, 10, 0, 0, 123456789, time.UTC)
	c, err := s.AskMergeCheck("t1", "desk", []byte(`{"Number":3}`), "m1", upTo)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := s.MergeCheckOf("t1"); !ok || got.ID != c.ID || got.Machine != "desk" || got.Mark != "m1" || got.Done || !got.UpTo.Equal(upTo) {
		t.Fatalf("the check kept = %+v %v", got, ok)
	}
	if cs, _ := s.TakeMergeChecks("laptop", "d2", 4); len(cs) != 0 {
		t.Errorf("another computer took it: %+v", cs)
	}
	if cs, _ := s.TakeMergeChecks("desk", "d1", 0); len(cs) != 0 {
		t.Errorf("the desk took it with no free slot: %+v", cs)
	}
	cs, err := s.TakeMergeChecks("desk", "d1", 4)
	if err != nil || len(cs) != 1 || cs[0].ID != c.ID || cs[0].Worker != "d1" || string(cs[0].Ask) != `{"Number":3}` {
		t.Fatalf("the desk took %+v, %v", cs, err)
	}
	if cs, _ := s.TakeMergeChecks("desk", "d1", 4); len(cs) != 0 {
		t.Errorf("it was handed again while the desk runs it: %+v", cs)
	}
	if stop, _ := s.RenewMergeChecks("d1", []int64{c.ID, 99}); len(stop) != 1 || stop[0] != 99 {
		t.Errorf("stop = %v", stop)
	}
	if err := s.EndMergeCheck(c.ID, "d2", []byte(`{}`), ""); !errors.Is(err, ErrNoMergeCheck) {
		t.Errorf("another device settled it: %v", err)
	}
	if err := s.EndMergeCheck(c.ID, "d1", []byte(`{"Tip":"abc"}`), ""); err != nil {
		t.Fatal(err)
	}
	got, _, _ := s.MergeCheckOf("t1")
	if !got.Done || string(got.Result) != `{"Tip":"abc"}` {
		t.Errorf("the check ended = %+v", got)
	}
	// Asking anew replaces it, and the computer can no longer settle the old one.
	n, _ := s.AskMergeCheck("t1", "desk", []byte(`{}`), "m2", upTo)
	if n.ID == c.ID {
		t.Errorf("the new check has the old one's id")
	}
	if err := s.EndMergeCheck(c.ID, "d1", nil, "late"); !errors.Is(err, ErrNoMergeCheck) {
		t.Errorf("the old check was settled: %v", err)
	}
	if err := s.DropMergeCheck(n.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.MergeCheckOf("t1"); ok {
		t.Errorf("the check dropped is still kept")
	}
	s.AskMergeCheck("t2", "desk", []byte(`{}`), "m", upTo)
	if tasks, _ := s.MergeCheckTasks(); len(tasks) != 1 || tasks[0] != "t2" {
		t.Errorf("tasks with a check = %v", tasks)
	}
	if err := s.DropMergeCheckOf("t2"); err != nil {
		t.Fatal(err)
	}
	if tasks, _ := s.MergeCheckTasks(); len(tasks) != 0 {
		t.Errorf("tasks with a check after dropping it = %v", tasks)
	}
}
