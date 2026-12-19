package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// computers pairs a computer of each name, on, with a slot, and returns their devices by name.
func computers(t *testing.T, s *Store, names ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range names {
		d, _, err := s.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
		out[name] = d.ID
	}
	return out
}

func claims(t *testing.T, s *Store, machine, device string) string {
	t.Helper()
	got, ok, err := s.ClaimFor(machine, device)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return ""
	}
	if got.Machine != machine || got.State != Running {
		t.Fatalf("%s claimed a task of %q, %s", machine, got.Machine, got.State)
	}
	return got.ID
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestATaskForAnyComputerGoesToTheFirstOfTheOrderWithRoom(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop", "shelf")
	must(t, s.SetMachineOrder([]string{"shelf", "laptop", "desk"}))
	first, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: AnyMachine})
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Error("the last of the order took a task with the first free")
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != "" {
		t.Error("the second of the order took a task with the first free")
	}
	if got := claims(t, s, "shelf", d["shelf"]); got != first.ID {
		t.Fatalf("the first of the order claimed %q", got)
	}
	second, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: AnyMachine})
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Error("the last took a task with the second free")
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != second.ID {
		t.Errorf("with the first full, the second claimed %q", got)
	}
	// One that is off, though a session on it still talks to kamar, or that updates kamar, does not hold the rest.
	third, _ := s.Add(Task{Source: "/src/demo", Text: "three", Machine: AnyMachine})
	must(t, s.Finish(first.ID, Done, nil, ""))
	must(t, s.Finish(second.ID, Done, nil, ""))
	s.db.Exec(`UPDATE devices SET asked_at = ? WHERE id = ?`, stamp(time.Now().Add(-time.Hour)), d["shelf"])
	must(t, s.TouchMachine(d["shelf"]))
	if _, err := s.SetUpdating(d["laptop"], true); err != nil {
		t.Fatal(err)
	}
	if got := claims(t, s, "desk", d["desk"]); got != third.ID {
		t.Errorf("with the first off and the second updating, the last claimed %q", got)
	}
}

func TestATaskForAnyComputerPassesTheOneAConversationJustFilled(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	chat, err := s.AddChat(ClaudeChat{Title: "hi", Machine: "desk", Device: d["desk"]})
	must(t, err)
	must(t, s.SetChatRunning(chat.ID, true))
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: AnyMachine})
	// Its claim, which waited for a task since before the conversation, still asks for one.
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Error("the first of the order took a task with its slot taken by a conversation")
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != task.ID {
		t.Errorf("the next of the order claimed %q", got)
	}
	must(t, s.SetChatRunning(chat.ID, false))
	next, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: AnyMachine})
	if got := claims(t, s, "desk", d["desk"]); got != next.ID {
		t.Errorf("once the conversation ended, the first claimed %q", got)
	}
}

func TestAComputerTakesOnlyTheTasksOfItsRepositories(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	must(t, s.SetMachineOrder([]string{"laptop", "desk"}))
	must(t, s.SetMachineRepos("laptop", []string{"/src/light"}))
	heavy, _ := s.Add(Task{Source: "/src/heavy", Text: "one", Machine: AnyMachine})
	own, _ := s.Add(Task{Source: "/src/heavy", Text: "put there before", Machine: "laptop"})
	if got := claims(t, s, "laptop", d["laptop"]); got != "" {
		t.Errorf("a free computer took %s, of a repository it does not take", got)
	}
	if got := claims(t, s, "desk", d["desk"]); got != heavy.ID {
		t.Errorf("the next of the order claimed %q", got)
	}
	light, _ := s.Add(Task{Source: "/src/light", Text: "two", Machine: AnyMachine})
	if got := claims(t, s, "laptop", d["laptop"]); got != light.ID {
		t.Errorf("it claimed %q of its own repository", got)
	}
	if err := s.CheckTakes("laptop", "/src/heavy"); !errors.Is(err, ErrNotTaken) {
		t.Errorf("CheckTakes = %v", err)
	}
	if got := s.HomeOf("laptop", "/src/heavy"); got != AnyMachine {
		t.Errorf("a new task of a repository the settings' computer does not take goes to %q", got)
	}
	must(t, s.SetMachineRepos("laptop", nil))
	must(t, s.Finish(light.ID, Done, nil, ""))
	if got := claims(t, s, "laptop", d["laptop"]); got != own.ID {
		t.Errorf("once it takes every repository, it claimed %q", got)
	}
}

func TestTheServerTakesTheTasksOfAnyComputerOnlyWhenToldOrAlone(t *testing.T) {
	s, _ := open(t)
	must(t, s.SetServerSlots(1))
	alone, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: AnyMachine})
	if got, ok, _ := s.Claim(); !ok || got.ID != alone.ID || got.Machine != "" {
		t.Errorf("with no other computer, the server claimed %q on %q", got.ID, got.Machine)
	}
	must(t, s.Finish(alone.ID, Done, nil, ""))
	d := computers(t, s, "desk")
	busy, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: "desk"})
	claims(t, s, "desk", d["desk"])
	waits, _ := s.Add(Task{Source: "/src/demo", Text: "three", Machine: AnyMachine})
	if got, ok, _ := s.Claim(); ok {
		t.Errorf("the server took %s though nobody gave it its repository", got.ID)
	}
	own, _ := s.Add(Task{Source: "/src/demo", Text: "four"})
	if got, _, _ := s.Claim(); got.ID != own.ID {
		t.Errorf("the server claimed %q, not its own task", got.ID)
	}
	must(t, s.Finish(own.ID, Done, nil, ""))
	must(t, s.SetMachineRepos(ServerMachine, []string{"/src/demo"}))
	if got, _, _ := s.Claim(); got.ID != waits.ID {
		t.Errorf("told to take the repository, the server claimed %q", got.ID)
	}
	must(t, s.Finish(waits.ID, Done, nil, ""))
	// Told to take every one, it takes those of a repository the user adds later, until it is as it came again.
	later, _ := s.Add(Task{Source: "/src/later", Text: "five", Machine: AnyMachine})
	if got, ok, _ := s.Claim(); ok {
		t.Errorf("the server took %s of a repository it does not take", got.ID)
	}
	must(t, s.SetServerTakesAny())
	if got, _, _ := s.Claim(); got.ID != later.ID {
		t.Errorf("told to take every repository, the server claimed %q", got.ID)
	}
	must(t, s.Finish(later.ID, Done, nil, ""))
	must(t, s.SetMachineRepos(ServerMachine, nil))
	s.Add(Task{Source: "/src/later", Text: "six", Machine: AnyMachine})
	if got, ok, _ := s.Claim(); ok {
		t.Errorf("as it comes, the server took %s of any computer", got.ID)
	}
	if got, _ := s.Get(busy.ID); got.State != Running {
		t.Errorf("the desk's task is %s", got.State)
	}
}

func TestChangingTheComputerOfAQueuedTask(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	if stopping, err := s.ChangeMachine(task.ID, "laptop"); err != nil || stopping {
		t.Fatalf("changing a queued task: %v, %v", stopping, err)
	}
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Error("the computer before still took it")
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != task.ID {
		t.Errorf("the new one claimed %q", got)
	}
	// One put on the server by hand is the server's, whatever the settings say of a task that never had a computer.
	back, _ := s.Add(Task{Source: "/src/demo", Text: "two", State: Backlog})
	if back.Placed {
		t.Error("a task nobody gave a computer says somebody did")
	}
	if _, err := s.ChangeMachine(back.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(back.ID); got.Machine != "" || !got.Placed {
		t.Errorf("on the server by hand: %q, %v", got.Machine, got.Placed)
	}
	if _, err := s.ChangeMachine("nope", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("changing one that is not there: %v", err)
	}
}

const oneRound = `{"Machine":"desk","Worktree":{"Dir":"/w","Branch":"b","Base":"origin/main"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`

func TestARunningTaskMovedStopsAndQueuesOnTheNewComputer(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	claims(t, s, "desk", d["desk"])
	must(t, s.Progress(task.ID, json.RawMessage(oneRound)))
	stopping, err := s.ChangeMachine(task.ID, "laptop")
	if err != nil || !stopping {
		t.Fatalf("moving a running task: %v, %v", stopping, err)
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != "" {
		t.Error("it ran on the new one before it stopped on the old")
	}
	if stop, _ := s.Renew(d["desk"], []string{task.ID}); len(stop) != 1 {
		t.Error("the old one was not told to stop it")
	}
	must(t, s.Finish(task.ID, Cancelled, json.RawMessage(`{"Machine":"desk"}`), "stopped on request"))
	got, _ := s.Get(task.ID)
	if got.State != Queued || got.Machine != "laptop" || got.Next != "" || got.Moving || got.Stopped != nil || !got.StopAsked.IsZero() ||
		!strings.HasPrefix(got.Reply, MovedOn) || !got.Moved() || !strings.Contains(string(got.Report), `"s1"`) {
		t.Fatalf("once it stopped: %+v %s", got, got.Report)
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != task.ID {
		t.Errorf("the new one claimed %q", got)
	}
	// Once it has its worktree there, what it left on the old one goes with the task's pull request.
	must(t, s.Progress(task.ID, json.RawMessage(strings.Replace(oneRound, `"desk"`, `"laptop"`, 1))))
	if got, _ := s.Get(task.ID); got.Moved() {
		t.Error("it still goes on elsewhere once it has its worktree here")
	}
	must(t, s.Finish(task.ID, Done, json.RawMessage(strings.Replace(oneRound, `"desk"`, `"laptop"`, 1)), ""))
	if ids, _ := s.TakeCleanups("desk"); len(ids) != 0 {
		t.Error("the old worktree went before the work was in")
	}
	must(t, s.WantCleanup(task.ID))
	for _, m := range []string{"desk", "laptop"} {
		if ids, err := s.TakeCleanups(m); err != nil || len(ids) != 1 || ids[0] != task.ID {
			t.Errorf("%s cleans %v, %v", m, ids, err)
		}
	}
}

func TestAMoveGoesOnWhenTheComputerStoppedAnsweringOrTheTaskIsCancelled(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	lapses, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	claims(t, s, "desk", d["desk"])
	must(t, s.Progress(lapses.ID, json.RawMessage(oneRound)))
	s.ChangeMachine(lapses.ID, "laptop")
	if n, err := s.Lapse(-time.Minute); err != nil || n != 1 {
		t.Fatalf("Lapse = %d, %v", n, err)
	}
	if got, _ := s.Get(lapses.ID); got.State != Queued || got.Machine != "laptop" {
		t.Errorf("a moved task of a computer that stopped answering is %s on %s", got.State, got.Machine)
	}
	// Cancelled in the queue, it belongs again to the computer with its worktree, and goes on on the new one.
	if _, err := s.Cancel(lapses.ID, Stop{By: StopByUser}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(lapses.ID); got.State != Cancelled || got.Machine != "desk" || got.Next != "laptop" {
		t.Errorf("cancelled: %s on %s, next %s", got.State, got.Machine, got.Next)
	}

	stops, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: "desk"})
	claims(t, s, "desk", d["desk"])
	s.ChangeMachine(stops.ID, "laptop")
	if _, err := s.Cancel(stops.ID, Stop{By: StopByUser}); err != nil {
		t.Fatal(err)
	}
	must(t, s.Finish(stops.ID, Cancelled, json.RawMessage(oneRound), "stopped on request"))
	if got, _ := s.Get(stops.ID); got.State != Cancelled {
		t.Errorf("cancelled while it moved, it is %s", got.State)
	}
}

func TestATaskWhoseNewAgentNeverStartedDoesNotGoOnInTheSessionOfAnotherComputer(t *testing.T) {
	for name, c := range map[string]struct {
		report string
		goesOn bool
	}{
		"nothing said from there":        {"", false},
		"cut before its agent started":   {`{"Machine":"laptop","NewAgent":{"After":1},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`, false},
		"cut once its agent was at work": {`{"Machine":"laptop","NewAgent":{"After":1},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}},{"Number":2,"Agent":{"SessionID":"s2"},"Told":"This one."}]}`, true},
	} {
		s, _ := open(t)
		d := computers(t, s, "desk", "laptop")
		task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
		claims(t, s, "desk", d["desk"])
		must(t, s.Finish(task.ID, Waiting, json.RawMessage(`{"Machine":"desk","Question":"Which?","Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`), ""))
		if _, err := s.ChangeMachine(task.ID, "laptop"); err != nil {
			t.Fatal(err)
		}
		must(t, s.Answer(task.ID, "This one."))
		claims(t, s, "laptop", d["laptop"])
		if c.report != "" {
			must(t, s.Progress(task.ID, json.RawMessage(c.report)))
		}
		if n, err := s.Lapse(-time.Minute); n != 1 || err != nil {
			t.Fatalf("%s: Lapse = %d, %v", name, n, err)
		}
		if got, _ := s.Get(task.ID); (got.State == Queued && got.Reply == ComputerBack) != c.goesOn {
			t.Errorf("%s: it is %s, told %q", name, got.State, got.Reply)
		}
	}
}

func TestATaskForAnyWhoseComputerWentOffIsToldWhereItGoesOn(t *testing.T) {
	for _, c := range []struct{ on, told string }{{"desk", ComputerBack}, {"laptop", MovedOn}} {
		s, _ := open(t)
		d := computers(t, s, "desk", "laptop")
		task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
		claims(t, s, "desk", d["desk"])
		must(t, s.Progress(task.ID, json.RawMessage(`{"Machine":"desk","Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`)))
		if _, err := s.ChangeMachine(task.ID, AnyMachine); err != nil {
			t.Fatal(err)
		}
		if n, err := s.Lapse(-time.Minute); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
		// The one before it in the order takes nothing meanwhile.
		other := "laptop"
		if c.on == other {
			other = "desk"
		}
		must(t, s.SetMachineRepos(other, []string{}))
		if got := claims(t, s, c.on, d[c.on]); got != task.ID {
			t.Fatalf("%s claimed %q", c.on, got)
		}
		if got, _ := s.Get(task.ID); got.Reply != c.told {
			t.Errorf("on %s, its agent is told %q", c.on, got.Reply)
		}
	}
}

func TestAnOldKamarIsGivenNoTaskAnotherComputerWorkedOn(t *testing.T) {
	for _, machine := range []string{"laptop", AnyMachine} {
		s, _ := open(t)
		d := computers(t, s, "desk", "laptop", "shelf")
		must(t, s.SetMachineOrder([]string{"laptop", "shelf", "desk"}))
		must(t, s.SetFlag(StaysWorker("laptop"), "v1.40.0"))
		task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
		claims(t, s, "desk", d["desk"])
		must(t, s.Finish(task.ID, Waiting, json.RawMessage(oneRound), ""))
		if _, err := s.ChangeMachine(task.ID, machine); err != nil {
			t.Fatal(err)
		}
		must(t, s.Answer(task.ID, "Go on."))
		if got := claims(t, s, "laptop", d["laptop"]); got != "" {
			t.Errorf("set to %s, the old kamar took it", machine)
		}
		if machine == AnyMachine {
			// Nor does it keep the task from the next one of the order.
			if got := claims(t, s, "shelf", d["shelf"]); got != task.ID {
				t.Errorf("the next of the order claimed %q", got)
			}
			fresh, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: AnyMachine})
			if got := claims(t, s, "laptop", d["laptop"]); got != fresh.ID {
				t.Errorf("the old kamar claimed %q, not the task nobody worked on", got)
			}
			continue
		}
		must(t, s.SetFlag(StaysWorker("laptop"), ""))
		if got := claims(t, s, "laptop", d["laptop"]); got != task.ID {
			t.Errorf("once updated, it claimed %q", got)
		}
	}
}

func TestATaskThatStartedMeanwhileIsNotStoppedByWhoWasNotTold(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	must(t, s.ChangeMachineOfIdle(task.ID, "laptop"))
	must(t, s.ChangeMachineOfIdle(task.ID, "desk"))
	claims(t, s, "desk", d["desk"])
	if err := s.ChangeMachineOfIdle(task.ID, "laptop"); !errors.Is(err, ErrBusy) {
		t.Errorf("while it runs: %v", err)
	}
	if got, _ := s.Get(task.ID); got.State != Running || got.Moving || got.Next != "" || !got.StopAsked.IsZero() {
		t.Errorf("it was changed: %+v", got)
	}
	must(t, s.ChangeMachineOfIdle(task.ID, AnyMachine))
	if stopping, err := s.ChangeMachine(task.ID, "laptop"); err != nil || !stopping {
		t.Errorf("told of it: %v, %v", stopping, err)
	}
}

func TestATaskThatWaitsRunsItsNextRoundOnTheNewComputer(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	claims(t, s, "desk", d["desk"])
	// Put on any computer while it runs, it goes on where it is.
	if stopping, err := s.ChangeMachine(task.ID, AnyMachine); err != nil || stopping {
		t.Fatalf("any computer for a running task: %v, %v", stopping, err)
	}
	must(t, s.Finish(task.ID, Waiting, json.RawMessage(oneRound), ""))
	if got, _ := s.Get(task.ID); got.State != Waiting || got.Machine != "desk" || got.Next != AnyMachine {
		t.Fatalf("it waits on %s, next %s", got.Machine, got.Next)
	}
	if _, err := s.ChangeMachine(task.ID, "laptop"); err != nil {
		t.Fatal(err)
	}
	must(t, s.Answer(task.ID, "Go on."))
	got, _ := s.Get(task.ID)
	if got.State != Queued || got.Machine != "laptop" || got.Next != "" || !got.Moved() || got.Reply != "Go on." {
		t.Fatalf("answered: %+v", got)
	}
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Error("the computer before took the round")
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != task.ID {
		t.Errorf("the new one claimed %q", got)
	}
	// A run that fails before it has a worktree there leaves the task to the computer that has one.
	must(t, s.Finish(task.ID, Failed, json.RawMessage(oneRound), "no network"))
	if got, _ := s.Get(task.ID); got.Machine != "desk" || got.Next != "laptop" || got.Moved() {
		t.Errorf("failed before its worktree: on %s, next %s", got.Machine, got.Next)
	}
}

func TestTasksOfBeforeKeepTheirComputer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	must(t, migrateTo(db, 51))
	for _, q := range []string{
		`INSERT INTO tasks (id, source, text, state, created_at, started_at, machine) VALUES ('a', '/s', 'x', 'waiting', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'desk')`,
		`INSERT INTO tasks (id, source, text, state, created_at, machine) VALUES ('b', '/s', 'x', 'queued', '2026-01-01T00:00:00Z', 'desk')`,
		`INSERT INTO tasks (id, source, text, state, created_at) VALUES ('c', '/s', 'x', 'backlog', '2026-01-01T00:00:00Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, want := range map[string]Task{"a": {Machine: "desk", RanOn: "desk", Placed: true}, "b": {Machine: "desk", Placed: true}, "c": {}} {
		if got, err := s.Get(id); err != nil || got.Machine != want.Machine || got.RanOn != want.RanOn || got.Placed != want.Placed || got.Moved() {
			t.Errorf("%s = %q, ran on %q, placed %v, %v", id, got.Machine, got.RanOn, got.Placed, err)
		}
	}
}
