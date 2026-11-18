package store

import (
	"strings"
	"testing"
)

func TestAComputerIsHandedThePublishingOfItsTaskOnce(t *testing.T) {
	s, _ := open(t)
	here, _ := s.Add(Task{Source: "/src", Text: "here"})
	desk, _ := s.Add(Task{Source: "/src", Text: "there", Machine: "desk"})
	if err := s.Finish(desk.ID, Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AskPublish(here.ID); err == nil {
		t.Errorf("a task of kamar's server was left to another computer")
	}
	if err := s.AskPublish(desk.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(desk.ID); !got.Publishing {
		t.Fatalf("the task does not wait to be published: %+v", got)
	}
	if ts, _ := s.TakePublishes("laptop", "d2"); len(ts) != 0 {
		t.Errorf("another computer was handed it: %+v", ts)
	}
	ts, err := s.TakePublishes("desk", "d1")
	if err != nil || len(ts) != 1 || ts[0].ID != desk.ID || ts[0].Worker != "d1" {
		t.Fatalf("the desk took %+v, %v", ts, err)
	}
	if err := s.AskPublish(desk.ID); err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.TakePublishes("desk", "d1"); len(ts) != 0 {
		t.Errorf("it was handed again while the desk publishes it: %+v", ts)
	}
	if err := s.Published(desk.ID, "github is down"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(desk.ID)
	if got.Publishing || !strings.HasPrefix(got.Error, "publishing: github is down") {
		t.Errorf("once it failed: publishing %v, error %q", got.Publishing, got.Error)
	}
}

func TestAnAnsweredTaskIsNotPublishedOnItsComputer(t *testing.T) {
	s, _ := open(t)
	desk, _ := s.Add(Task{Source: "/src", Text: "there", Machine: "desk"})
	if err := s.AskPublish(desk.ID); err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.TakePublishes("desk", "d1"); len(ts) != 0 {
		t.Errorf("a task that has not ended was handed to be published: %+v", ts)
	}
	if err := s.Finish(desk.ID, Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(desk.ID, "one more thing"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(desk.ID)
	if got.Publishing || got.State != Queued {
		t.Fatalf("once answered: %s, publishing %v", got.State, got.Publishing)
	}
	if err := s.Finish(desk.ID, Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.TakePublishes("desk", "d1"); len(ts) != 0 {
		t.Errorf("the publishing asked before the answer was handed after it: %+v", ts)
	}
}

func TestAPublishingThatFailsAfterTheTaskWentOnLeavesItBe(t *testing.T) {
	s, _ := open(t)
	desk, _ := s.Add(Task{Source: "/src", Text: "there", Machine: "desk"})
	s.Finish(desk.ID, Done, nil, "")
	s.AskPublish(desk.ID)
	if ts, _ := s.TakePublishes("desk", "d1"); len(ts) != 1 {
		t.Fatalf("handed %+v", ts)
	}
	if err := s.Answer(desk.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	if err := s.Published(desk.ID, "the worktree moved on"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(desk.ID); got.Error != "" || got.Publishing {
		t.Errorf("the task that went on got error %q, publishing %v", got.Error, got.Publishing)
	}
}
