package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTasksSayHowTheyStartAndChangeIt(t *testing.T) {
	s, _ := world(t)
	var first, second struct {
		ID    string
		State string
		Start string `json:"start_mode"`
	}
	callOK(t, s, "add_task", `{"repo":"api","task":"First"}`, &first)
	callOK(t, s, "add_task", fmt.Sprintf(`{"repo":"api","task":"Second","start_mode":"auto","after":[%q]}`, first.ID[:5]), &second)
	if second.State != "backlog" || second.Start != "auto" {
		t.Fatalf("an automatic task added = %+v", second)
	}
	var got taskLine
	callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, second.ID), &got)
	if got.Start != "auto" || !slices.Equal(got.After, []string{first.ID}) || got.Position == 0 {
		t.Fatalf("get_task of the automatic task = start %q after %v at %d", got.Start, got.After, got.Position)
	}
	var lines []taskLine
	callOK(t, s, "list_tasks", `{"state":"backlog"}`, &lines)
	if len(lines) != 2 || lines[0].ID != second.ID || lines[1].Start != "manual" || lines[0].Position <= lines[1].Position {
		t.Fatalf("list_tasks of the backlog = %+v", lines)
	}
	var changed taskLine
	callOK(t, s, "set_start", fmt.Sprintf(`{"id":%q,"start_mode":"manual","after":[],"move":"top"}`, second.ID), &changed)
	if changed.Start != "manual" || len(changed.After) != 0 {
		t.Fatalf("set_start to manual after none = %+v", changed)
	}
	backlog, _ := s.Store.Backlog()
	if len(backlog) != 2 || backlog[0].ID != second.ID {
		t.Fatalf("moved to the top, the backlog is %v", backlog)
	}
	callOK(t, s, "set_start", fmt.Sprintf(`{"id":%q,"before":%q}`, second.ID, first.ID), &got)
	callOK(t, s, "set_start", fmt.Sprintf(`{"id":%q,"move":"down"}`, second.ID), &got)
	if backlog, _ = s.Store.Backlog(); backlog[1].ID != second.ID {
		t.Fatalf("moved down, the backlog is %v", backlog)
	}
	if text, failed := call(t, s, "set_start", fmt.Sprintf(`{"id":%q,"after":[%q]}`, first.ID, first.ID)); !failed || !strings.Contains(text, "itself") {
		t.Errorf("a task after itself: %q", text)
	}
	if text, failed := call(t, s, "add_task", `{"repo":"api","task":"x","start_mode":"sometimes"}`); !failed || !strings.Contains(text, "manual or auto") {
		t.Errorf("a wrong start mode: %q", text)
	}
	if err := s.Store.Begin(first.ID, ""); err != nil {
		t.Fatal(err)
	}
	if text, failed := call(t, s, "set_start", fmt.Sprintf(`{"id":%q,"start_mode":"auto"}`, first.ID)); !failed || !strings.Contains(text, "only a task of the backlog") {
		t.Errorf("changing a queued task: %q", text)
	}
	if task, _ := s.Store.Get(second.ID); task.Start != store.Manual || len(task.After) != 0 {
		t.Errorf("the store keeps %s after %v", task.Start, task.After)
	}
}
