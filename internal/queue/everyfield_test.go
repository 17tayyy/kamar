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
// do with it, Reply and Report, which Exec's run gives the factory itself as the round it goes on from, and OwnGates, which
// says in its GatesNow which gates it passes, and Reviews, whose pull request Exec's job gives it.
var notForTheFactory = []string{"WantsPR", "State", "Report", "PRNumber", "PRURL", "Error", "Created", "Started", "Finished", "StopAsked",
	"Proposal", "Placed", "Next", "Moving", "Worker", "Lease", "Reply", "Publishing", "FirstStarted", "Worked", "IssueRead", "Stopped",
	"Start", "After", "Position", "Demoted", "Schedule", "Guard", "Chat", "OwnGates", "Outline", "Handed", "Reviews"}

// A field added to store.Task has to be put in TaskOf or in notForTheFactory.
func TestEachFieldOfATaskReachesTheFactory(t *testing.T) {
	// A task of report, as Investigates means nothing for another.
	base := store.Task{ReportOnly: true}
	was := TaskOf(base, config.TaskSettings{})
	for field, task := range everyfield.Changed(base) {
		reaches, left := !reflect.DeepEqual(TaskOf(task, config.TaskSettings{}), was), slices.Contains(notForTheFactory, field)
		if reaches == left {
			t.Errorf("Task.%s: it reaches the factory = %v, and notForTheFactory has it = %v", field, reaches, left)
		}
	}
}

// goesBy is what a run of a task by e goes by: its job, with what the functions of its factory say.
func goesBy(e Exec) []any {
	j := e.job(context.Background(), store.Task{Plan: true})
	return []any{j.task, j.factory.Identity, everyfield.Says(j.factory), j.liveEvery, j.liveLimit}
}

// A setting added to config.TaskSettings has to change the factory a task runs with, the task as the factory takes it, or
// the rest of its job, on kamar's server and on the user's computers, which both run them with Configure.
func TestEachSettingOfATaskReachesItsRun(t *testing.T) {
	by := func(s config.TaskSettings) []any {
		var e Exec
		e.Configure(func(string) config.TaskSettings { return s }, func(author string) (repo.Identity, bool) { return repo.Identity{Name: author}, true })
		return goesBy(e)
	}
	was := by(config.TaskSettings{})
	for field, s := range everyfield.Changed(config.TaskSettings{}) {
		if reflect.DeepEqual(by(s), was) {
			t.Errorf("TaskSettings.%s changes nothing of how a task runs: put it in TaskOf, or in a Configure", field)
		}
	}
}

// notOfTheRun are the functions of Exec a run does not go by: they hear of it, or publish it.
var notOfTheRun = []string{"Publisher", "OnFinish", "OnStart", "OnPlanned"}

// A function added to Exec, as for something new the server hands with a task, has to be put in job or in notOfTheRun.
func TestEachFunctionOfExecReachesTheRun(t *testing.T) {
	for field, e := range everyfield.Answering(Exec{}) {
		if slices.Contains(notOfTheRun, field) {
			continue
		}
		if reflect.DeepEqual(goesBy(e[0]), goesBy(e[1])) {
			t.Errorf("Exec.%s changes nothing of how a task runs: put it in job", field)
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
