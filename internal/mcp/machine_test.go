package mcp

import (
	"fmt"
	"strings"
	"testing"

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
