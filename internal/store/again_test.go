package store

import (
	"reflect"
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/everyfield"
)

// staysWithTheTask are the fields of a task that one that asks the same again does not get: how it went, who made it, and
// when it starts.
var staysWithTheTask = []string{"ID", "State", "Report", "PRNumber", "PRURL", "Error", "Created", "Started", "Finished", "StopAsked",
	"Proposal", "Moving", "RanOn", "Worker", "Lease", "Reply", "Publishing", "FirstStarted", "Worked", "Plan", "IssueRead", "Stopped",
	"Start", "After", "Position", "Demoted", "Schedule", "Guard", "Chat", "Outline", "Handed", "Reviews"}

// Every field of a task reaches the task that asks the same again, and the store keeps it, or is one that stays: a field
// added to Task has to be put in Again or in staysWithTheTask.
func TestEachFieldOfATaskReachesTheOneThatAsksItAgain(t *testing.T) {
	s, _ := open(t)
	was := s.Again(Task{})
	for field, task := range everyfield.Changed(Task{}) {
		reaches, stays := !reflect.DeepEqual(s.Again(task), was), slices.Contains(staysWithTheTask, field)
		if reaches == stays {
			t.Errorf("Task.%s: it reaches the task that asks the same = %v, and staysWithTheTask has it = %v", field, reaches, stays)
		}
	}
	asked := s.Again(everyfield.Full[Task]())
	own, err := s.AddOwnIssue(OwnIssue{Title: "One", Project: "api"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	asked.OwnIssue = own.Ref
	added, err := s.Add(asked)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := s.Get(added.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, k := reflect.ValueOf(asked), reflect.ValueOf(kept)
	for _, f := range reflect.VisibleFields(a.Type()) {
		if v := a.FieldByIndex(f.Index); !v.IsZero() && !reflect.DeepEqual(v.Interface(), k.FieldByIndex(f.Index).Interface()) {
			t.Errorf("Task.%s: asked %v, and the store kept %v", f.Name, v, k.FieldByIndex(f.Index))
		}
	}
}
