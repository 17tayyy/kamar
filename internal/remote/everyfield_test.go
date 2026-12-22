package remote

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/17tayyy/kamar/internal/everyfield"
	"github.com/17tayyy/kamar/internal/repo"
)

// A field added to a task, to its settings or to what the server hands with them has to reach the computer that runs it.
func TestEachFieldOfATaskReachesTheComputer(t *testing.T) {
	sent := everyfield.Full[ClaimedTask]()
	data, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}
	var got ClaimedTask
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, sent) {
		t.Errorf("the server sent\n%+v\nand the computer got\n%+v", sent, got)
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
	was := says(ClaimedTask{})
	for field, ct := range everyfield.Changed(ClaimedTask{}) {
		// The task itself is what run hands Exec.
		if field != "Task" && reflect.DeepEqual(says(ct), was) {
			t.Errorf("ClaimedTask.%s changes nothing of how the computer runs the task: put it in exec", field)
		}
	}
}
