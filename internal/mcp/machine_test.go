package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func TestATasksComputerChangesAtAnyMoment(t *testing.T) {
	s, _ := world(t)
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Store.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
	}
	var added struct{ ID string }
	callOK(t, s, "add_task", `{"repo":"api","task":"First","machine":"any"}`, &added)
	task, _ := s.Store.Get(added.ID)
	if task.Machine != store.AnyMachine {
		t.Fatalf("add_task on any put it on %q", task.Machine)
	}
	var out struct{ State, Machine, Note string }
	set := func(machine string) {
		t.Helper()
		out.Note = ""
		callOK(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":%q}`, task.ID, machine), &out)
	}
	set("laptop")
	if out.Machine != "laptop" || out.State != "backlog" {
		t.Errorf("set_machine in the backlog = %+v", out)
	}
	// Started with no computer said, it runs on the one it has.
	callOK(t, s, "start_task", fmt.Sprintf(`{"id":%q}`, task.ID), &out)
	if got, _ := s.Store.Get(task.ID); got.Machine != "laptop" || got.State != store.Queued {
		t.Errorf("started, it is %s on %q", got.State, got.Machine)
	}
	set("server")
	if got, _ := s.Store.Get(task.ID); out.Machine != "server" || got.Machine != "" {
		t.Errorf("on the server it is on %q: %+v", got.Machine, out)
	}
	if err := s.Store.SetMachineRepos("desk", []string{"/elsewhere"}); err != nil {
		t.Fatal(err)
	}
	if text, failed := call(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":"desk"}`, task.ID)); !failed || !strings.Contains(text, "does not take") {
		t.Errorf("on one that does not take its repository: %q", text)
	}
	if text, failed := call(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":"nowhere"}`, task.ID)); !failed || !strings.Contains(text, "no computer named") {
		t.Errorf("on one kamar does not know: %q", text)
	}
	if text, failed := call(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":""}`, task.ID)); !failed || !strings.Contains(text, "say where") {
		t.Errorf("with no computer: %q", text)
	}
}

func TestMovingATaskSaysWhenItStartsFromTheBeginning(t *testing.T) {
	s, _ := world(t)
	devices := map[string]string{}
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		s.Store.SetMachine(d.ID, name, 1)
		devices[name] = d.ID
	}
	task, _ := s.Store.Add(store.Task{Source: src, Text: "Ask first", Machine: "desk"})
	var line struct {
		WorkedOn string `json:"worked_on"`
	}
	var out struct{ Note string }
	set := func(machine string) string {
		t.Helper()
		callOK(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":%q}`, task.ID, machine), &out)
		return out.Note
	}
	if note := set("laptop"); strings.Contains(note, "from the start") {
		t.Errorf("a task that never ran: %q", note)
	}
	set("desk")
	if _, ok, err := s.Store.ClaimFor("desk", devices["desk"]); !ok || err != nil {
		t.Fatalf("desk took nothing: %v", err)
	}
	data, _ := json.Marshal(factory.Report{Machine: "desk", Question: "Which?", Worktree: repo.Worktree{Dir: "/w/" + task.ID, Branch: "kamar/" + task.ID},
		Rounds: []factory.Round{{Number: 1, Agent: agent.Result{Text: "Which?", SessionID: "s-1"}}}})
	if err := s.Store.Finish(task.ID, store.Waiting, data, ""); err != nil {
		t.Fatal(err)
	}
	// Answered, it waits in desk's queue with a round behind and nothing published.
	callOK(t, s, "answer_task", fmt.Sprintf(`{"id":%q,"answer":"This one."}`, task.ID), &out)
	callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, task.ID), &line)
	if line.WorkedOn != "desk" {
		t.Errorf("get_task says desk's work is on %q", line.WorkedOn)
	}
	if note := set("laptop"); !strings.Contains(note, "it runs on laptop, from the start") || !strings.Contains(note, "stays on desk") {
		t.Errorf("queued, to another computer: %q", note)
	}
	if note := set("any"); !strings.Contains(note, "from the start if that is not desk") {
		t.Errorf("queued, to any: %q", note)
	}
	if note := set("desk"); strings.Contains(note, "from the start") {
		t.Errorf("queued, back to the one that has its work: %q", note)
	}

	// Once another computer worked on it, going back is not starting from nothing.
	set("laptop")
	if _, ok, err := s.Store.ClaimFor("laptop", devices["laptop"]); !ok || err != nil {
		t.Fatalf("laptop took nothing: %v", err)
	}
	data, _ = json.Marshal(factory.Report{Machine: "laptop", Worktree: repo.Worktree{Dir: "/w/" + task.ID, Branch: "kamar/" + task.ID},
		NewAgent: &factory.NewAgent{After: 1}, Rounds: []factory.Round{{Number: 1, Machine: "desk", Agent: agent.Result{SessionID: "s-1"}},
			{Number: 2, Machine: "laptop", Agent: agent.Result{SessionID: "s-2"}}}})
	if err := s.Store.Finish(task.ID, store.Done, data, ""); err != nil {
		t.Fatal(err)
	}
	if note := set("desk"); !strings.Contains(note, "from what it did there before") || !strings.Contains(note, "stays on laptop") {
		t.Errorf("done on laptop, back to desk: %q", note)
	}
}

func TestTheSessionOfAMovedTaskIsWhereItRan(t *testing.T) {
	s, _ := world(t)
	devices := map[string]string{}
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		s.Store.SetMachine(d.ID, name, 1)
		devices[name] = d.ID
	}
	task, _ := s.Store.Add(store.Task{Source: src, Text: "Ask first", Machine: "desk"})
	if _, ok, err := s.Store.ClaimFor("desk", devices["desk"]); !ok || err != nil {
		t.Fatalf("desk took nothing: %v", err)
	}
	rep := factory.Report{Machine: "desk", Question: "Which?", Worktree: repo.Worktree{Dir: "/w/it", Branch: "kamar/it"},
		Rounds: []factory.Round{{Number: 1, Agent: agent.Result{Text: "Which?", SessionID: "s-1"}}}}
	data, _ := json.Marshal(rep)
	if err := s.Store.Finish(task.ID, store.Waiting, data, ""); err != nil {
		t.Fatal(err)
	}
	get := func() (v taskView) {
		t.Helper()
		callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, task.ID), &v)
		return v
	}
	callOK(t, s, "answer_task", fmt.Sprintf(`{"id":%q,"answer":"This one."}`, task.ID), &struct{}{})
	for _, machine := range []string{"laptop", "any", "laptop"} {
		callOK(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":%q}`, task.ID, machine), &struct{}{})
		if v := get(); v.State != "queued" || v.ResumeOn != "desk" || v.Resume == "" {
			t.Errorf("queued on %s, its session is %q on %q", machine, v.Resume, v.ResumeOn)
		}
	}
	// Its setup fails there: no session to go on in by hand, and a new agent starts once it is told to go on.
	if _, ok, err := s.Store.ClaimFor("laptop", devices["laptop"]); !ok || err != nil {
		t.Fatalf("laptop took nothing: %v", err)
	}
	rep.Machine, rep.Question, rep.NeedsHuman, rep.Why, rep.NewAgent = "laptop", "", true, "the setup of its worktree failed", &factory.NewAgent{After: 1}
	data, _ = json.Marshal(rep)
	if err := s.Store.Finish(task.ID, store.NeedsHuman, data, ""); err != nil {
		t.Fatal(err)
	}
	if v := get(); v.Resume != "" || !v.CanGoOn {
		t.Errorf("once its setup failed on laptop, it resumes %q on %q, and can go on: %v", v.Resume, v.ResumeOn, v.CanGoOn)
	}
	// Nor once Claude Code is signed out there: what it left is a session with nothing in it.
	rep.Why = agent.ErrSignedOut.Error()
	rep.Rounds = append(rep.Rounds, factory.Round{Number: 2, Machine: "laptop", Agent: agent.Result{Text: "Please log in.", SessionID: "nothing"}})
	data, _ = json.Marshal(rep)
	if ok, err := s.Store.Leave(task.ID, store.NeedsHuman, data, rep.Why); !ok || err != nil {
		t.Fatal(err)
	}
	if v := get(); v.Resume != "" || !v.CanGoOn {
		t.Errorf("once Claude Code was signed out on laptop, it resumes %q on %q, and can go on: %v", v.Resume, v.ResumeOn, v.CanGoOn)
	}
}

func TestTheWorkOfATaskStaysWhereItWasUntilAnAgentStartsElsewhere(t *testing.T) {
	s, _ := world(t)
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		s.Store.SetMachine(d.ID, name, 1)
	}
	task, _ := s.Store.Add(store.Task{Source: src, Text: "Work", Machine: "laptop"})
	if _, ok, err := s.Store.ClaimFor("laptop", ""); !ok || err != nil {
		t.Fatalf("laptop took nothing: %v", err)
	}
	// It worked on desk, and its setup failed on laptop, where the user had moved it.
	rep := factory.Report{Machine: "laptop", NeedsHuman: true, Why: "the setup of its worktree failed", Worktree: repo.Worktree{Dir: "/w/it", Branch: "kamar/it"},
		Rounds:   []factory.Round{{Number: 1, Machine: "desk", Agent: agent.Result{Text: "Which?", SessionID: "s-1"}}},
		NewAgent: &factory.NewAgent{After: 1, Left: &factory.Report{Machine: "desk"}}}
	data, _ := json.Marshal(rep)
	if err := s.Store.Finish(task.ID, store.NeedsHuman, data, ""); err != nil {
		t.Fatal(err)
	}
	var view taskView
	callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, task.ID), &view)
	if view.WorkedOn != "desk" || view.Machine != "laptop" {
		t.Errorf("on %s, its work is on %q, not on desk", view.Machine, view.WorkedOn)
	}
	var out struct{ Note string }
	callOK(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":"desk"}`, task.ID), &out)
	if strings.Contains(out.Note, "from the start") {
		t.Errorf("back where its work is, it says %q", out.Note)
	}
	callOK(t, s, "answer_task", fmt.Sprintf(`{"id":%q,"answer":"Go on."}`, task.ID), &out)
	if !strings.Contains(out.Note, "its agent goes on where it was, on desk") {
		t.Errorf("told to go on there, it says %q", out.Note)
	}
}

func TestATaskThatSaidNothingGoesOnOnlyOnceMoved(t *testing.T) {
	s, _ := world(t)
	d, _, err := s.Store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	s.Store.SetMachine(d.ID, "desk", 1)
	task, _ := s.Store.Add(store.Task{Source: src, Text: "Work", Machine: "desk"})
	// Its computer goes off twice before its agent starts: kamar has it start anew there only once.
	for range 2 {
		if _, ok, err := s.Store.ClaimFor("desk", d.ID); !ok || err != nil {
			t.Fatalf("the desk took nothing: %v", err)
		}
		if n, err := s.Store.Lapse(-time.Minute); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
	}
	canGoOn := func() bool {
		t.Helper()
		var out struct {
			CanGoOn bool `json:"can_go_on"`
		}
		callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, task.ID), &out)
		full := out.CanGoOn
		out.CanGoOn = false
		callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q,"short":true}`, task.ID), &out)
		if out.CanGoOn != full {
			t.Errorf("get_task says it can go on: %v, and with short: %v", full, out.CanGoOn)
		}
		return full
	}
	if canGoOn() {
		t.Error("with its computer off and nothing said, get_task says it can go on")
	}
	callOK(t, s, "set_machine", fmt.Sprintf(`{"id":%q,"machine":"server"}`, task.ID), &struct{}{})
	if !canGoOn() {
		t.Error("moved to the server, get_task says it cannot go on")
	}
}
