package queue

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/everyfield"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// notForTheFactory are the fields of a task the factory does not take from TaskOf: what the queue, the store and the apps
// do with it, and Reply and Report, which Exec's run gives the factory itself as the round it goes on from.
var notForTheFactory = []string{"WantsPR", "State", "Report", "PRNumber", "PRURL", "Error", "Created", "Started", "Finished", "StopAsked",
	"Proposal", "Placed", "Next", "Moving", "Worker", "Lease", "Reply", "Publishing", "FirstStarted", "Worked", "IssueRead", "Stopped",
	"Start", "After", "Position", "Demoted", "Schedule", "Guard", "Chat"}

// A field added to store.Task has to be put in TaskOf or in notForTheFactory.
func TestEachFieldOfATaskReachesTheFactory(t *testing.T) {
	// A task of report, as Investigates means nothing for another.
	base := store.Task{ReportOnly: true}
	was := TaskOf(base)
	for field, task := range everyfield.Changed(base) {
		reaches, left := !reflect.DeepEqual(TaskOf(task), was), slices.Contains(notForTheFactory, field)
		if reaches == left {
			t.Errorf("Task.%s: it reaches the factory = %v, and notForTheFactory has it = %v", field, reaches, left)
		}
	}
}

// A setting added to config.TaskSettings has to change how Exec or its factory run a task, on kamar's server and on the
// user's computers, which both run them with Configure.
func TestEachSettingOfATaskReachesItsRun(t *testing.T) {
	says := func(s config.TaskSettings) [2]map[string][]any {
		var e Exec
		e.Configure(func(string) config.TaskSettings { return s }, func(author string) (repo.Identity, bool) { return repo.Identity{Name: author}, true })
		return [2]map[string][]any{everyfield.Says(e), everyfield.Says(e.Factory)}
	}
	was := says(config.TaskSettings{})
	for field, s := range everyfield.Changed(config.TaskSettings{}) {
		if reflect.DeepEqual(says(s), was) {
			t.Errorf("TaskSettings.%s changes nothing of how a task runs: put it in Configure", field)
		}
	}
}

func TestTheWorkerKeepsThePlansLimitsForTheOtherProcesses(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := KeptLimits(s); got != (plan.Limits{FiveHour: 0.9, SevenDay: 0.9}) {
		t.Errorf("before any worker, the limits are %+v", got)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	for _, want := range []plan.Limits{{FiveHour: 0.8, SevenDay: 0.7}, {}} {
		if err := (&Worker{Exec: Exec{Store: s}, Pause: want}).Run(ctx); err != nil {
			t.Fatal(err)
		}
		if got := KeptLimits(s); got != want {
			t.Errorf("a worker with the limits %+v kept %+v", want, got)
		}
	}
}
