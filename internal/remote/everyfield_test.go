package remote

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/everyfield"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// A field added to a task, to its settings or to what the server hands with them has to reach the computer that runs it.
func TestEachFieldOfATaskReachesTheComputer(t *testing.T) {
	sent := map[string]ClaimedTask{}
	for field, ct := range everyfield.Changed(ClaimedTask{}) {
		sent["ClaimedTask."+field] = ct
	}
	for field, task := range everyfield.Changed(store.Task{}) {
		sent["Task."+field] = ClaimedTask{Task: task}
	}
	for field, ct := range sent {
		// These stay in the server's store: what its lists show of a report, and that a task was handed and not answered for.
		ct.Task.Outline, ct.Task.Handed = nil, false
		// A task the store gives always has a report, null when it has none yet.
		if ct.Task.Report == nil {
			ct.Task.Report = json.RawMessage("null")
		}
		data, err := json.Marshal(ct)
		if err != nil {
			t.Fatal(err)
		}
		var got ClaimedTask
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, ct) {
			t.Errorf("%s: the computer does not get it as the server sent it", field)
		}
	}
}

// And the computer has to run the task by it: a field added to ClaimedTask has to change what exec makes of it.
func TestTheComputerRunsATaskByAllTheServerHandsWithIt(t *testing.T) {
	w := &Worker{Identity: func(author string) (repo.Identity, bool) { return repo.Identity{Name: author}, true }}
	says := func(ct ClaimedTask) [2]map[string][]any {
		e := w.exec(context.Background(), ct)
		// These reach GitHub, with the token Token says.
		return [2]map[string][]any{everyfield.Says(e, "Publisher"), everyfield.Says(e.Factory, "Visibility")}
	}
	// The task itself is what run hands Exec, and the account it goes with is the computer's, which run settles before
	// exec: TestATaskRunsWithTheAccountChosenJustBefore checks both of its fields.
	elsewhere := []string{"Task", "Paid", "Account"}
	was := says(ClaimedTask{})
	for field, ct := range everyfield.Changed(ClaimedTask{}) {
		if !slices.Contains(elsewhere, field) && reflect.DeepEqual(says(ct), was) {
			t.Errorf("ClaimedTask.%s changes nothing of how the computer runs the task: put it in exec", field)
		}
	}
}
