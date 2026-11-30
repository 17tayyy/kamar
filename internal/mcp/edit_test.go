package mcp

import (
	"fmt"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestEditTaskRewritesATaskOfTheBacklogOnly(t *testing.T) {
	s, ids := world(t)
	var added struct{ ID string }
	callOK(t, s, "add_task", `{"repo":"api","task":"Make it slow"}`, &added)
	var got struct{ ID string }
	callOK(t, s, "edit_task", fmt.Sprintf(`{"id":%q,"task":"  Make it fast\nwith a cache  "}`, added.ID[:5]), &got)
	if got.ID != added.ID {
		t.Errorf("edit_task gave %q for %q", got.ID, added.ID)
	}
	if task, _ := s.Store.Get(added.ID); task.Text != "Make it fast\nwith a cache" || task.State != store.Backlog {
		t.Errorf("the edited task = %q, %s", task.Text, task.State)
	}
	if text, failed := call(t, s, "edit_task", fmt.Sprintf(`{"id":%q,"task":"  "}`, added.ID)); !failed {
		t.Errorf("an empty text: %q", text)
	}
	for _, name := range []string{"queued", "running", "done"} {
		text, failed := call(t, s, "edit_task", fmt.Sprintf(`{"id":%q,"task":"Something else"}`, ids[name]))
		if !failed || text != "the task is running or queued: only a task of the backlog can be edited" {
			t.Errorf("editing a %s task: %q", name, text)
		}
		if task, _ := s.Store.Get(ids[name]); task.Text != "Make it "+name+"\nwith detail" {
			t.Errorf("the %s task now asks %q", name, task.Text)
		}
	}
}
