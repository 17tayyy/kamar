package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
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

func TestAQueuedTaskIsPutBackInTheBacklog(t *testing.T) {
	s, _ := world(t)
	var first, task struct{ ID string }
	callOK(t, s, "add_task", `{"repo":"api","task":"First"}`, &first)
	callOK(t, s, "add_task", fmt.Sprintf(`{"repo":"api","task":"Second","machine":"server","start":true,"after":[%q]}`, first.ID), &task)
	var got struct {
		taskLine
		Note string
	}
	callOK(t, s, "unqueue_task", fmt.Sprintf(`{"id":%q}`, task.ID[:6]), &got)
	if got.ID != task.ID || got.State != "backlog" || got.Start != "manual" || !slices.Equal(got.After, []string{first.ID}) || !strings.Contains(got.Note, "until the user starts it") {
		t.Fatalf("unqueue_task = %+v", got)
	}
	if backlog, _ := s.Store.Backlog(); backlog[0].ID != task.ID || backlog[0].Text != "Second" {
		t.Errorf("the backlog is %v", backlog)
	}
	callOK(t, s, "start_task", fmt.Sprintf(`{"id":%q}`, task.ID), &task)
	if err := s.Store.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if text, failed := call(t, s, "unqueue_task", fmt.Sprintf(`{"id":%q}`, task.ID)); !failed || !strings.Contains(text, "has already started: to stop it, cancel it") {
		t.Errorf("a task that runs: %q", text)
	}
	if text, failed := call(t, s, "unqueue_task", `{"id":"nope"}`); !failed || !strings.Contains(text, "no such task") {
		t.Errorf("no task: %q", text)
	}
}

// TestPuttingATaskBackSaysWhenItStartsAgain has the factory take the manual tasks too: the one put back starts again.
func TestPuttingATaskBackSaysWhenItStartsAgain(t *testing.T) {
	s, ids := world(t)
	c := s.Config.Get()
	c.Autostart.On, c.Autostart.Manual = true, true
	s.Config = config.Fixed(c)
	var got struct{ Note string }
	callOK(t, s, "unqueue_task", fmt.Sprintf(`{"id":%q}`, ids["queued"]), &got)
	if !strings.Contains(got.Note, "autostart.manual") {
		t.Errorf("unqueue_task = %+v", got)
	}
}

func TestATaskOfTheBacklogMovesAmongTheIssuesOfKamarToo(t *testing.T) {
	s, _ := world(t)
	var a, b struct{ ID string }
	callOK(t, s, "add_task", `{"repo":"api","task":"A"}`, &a)
	callOK(t, s, "add_task", `{"repo":"api","task":"B"}`, &b)
	issue, err := s.Store.AddOwnIssue(store.OwnIssue{Title: "x", Project: "Bloom"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{a.ID: "A", b.ID: "B", issue.Ref: "issue"}
	order := func() string {
		t.Helper()
		out := make([]string, len(names))
		for key, name := range names {
			at, err := s.Store.PlaceOf(key)
			if err != nil || at < 0 {
				t.Fatalf("%s is at %d, %v", name, at, err)
			}
			out[at] = name
		}
		return strings.Join(out, " ")
	}
	if err := s.Store.Move(issue.Ref, 0); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ args, want string }{
		{fmt.Sprintf(`{"id":%q,"before":%q}`, b.ID, a.ID), "issue B A"},
		{fmt.Sprintf(`{"id":%q,"move":"top"}`, a.ID), "A issue B"},
		{fmt.Sprintf(`{"id":%q,"move":"down"}`, a.ID), "issue A B"},
		{fmt.Sprintf(`{"id":%q,"position":1}`, b.ID), "B issue A"},
		{fmt.Sprintf(`{"id":%q,"move":"up"}`, a.ID), "B A issue"},
		{fmt.Sprintf(`{"id":%q,"move":"up"}`, b.ID), "B A issue"},
		{fmt.Sprintf(`{"id":%q,"move":"bottom"}`, b.ID), "A issue B"},
		{fmt.Sprintf(`{"id":%q,"before":%q}`, a.ID, b.ID), "issue A B"},
		{fmt.Sprintf(`{"id":%q,"below":%q}`, a.ID, b.ID), "issue B A"},
		{fmt.Sprintf(`{"id":%q,"move":"top"}`, a.ID), "A issue B"},
		{fmt.Sprintf(`{"id":%q,"below":%q}`, b.ID, a.ID), "A B issue"},
		{fmt.Sprintf(`{"id":%q,"below":%q}`, b.ID, a.ID), "A B issue"},
	} {
		callOK(t, s, "set_start", step.args, &struct{}{})
		if got := order(); got != step.want {
			t.Errorf("after set_start %s the order is %s, want %s", step.args, got, step.want)
		}
	}
	if text, failed := call(t, s, "set_start", fmt.Sprintf(`{"id":%q,"before":%q}`, a.ID, a.ID)); !failed || !strings.Contains(text, "not in the backlog") {
		t.Errorf("a task before itself: %q", text)
	}
	if text, failed := call(t, s, "set_start", fmt.Sprintf(`{"id":%q,"below":%q}`, a.ID, a.ID)); !failed || !strings.Contains(text, "not in the backlog") {
		t.Errorf("a task below itself: %q", text)
	}
	if text, failed := call(t, s, "set_start", fmt.Sprintf(`{"id":%q,"before":%q,"below":%q}`, a.ID, b.ID, b.ID)); !failed || !strings.Contains(text, "not both") {
		t.Errorf("a task before and below another: %q", text)
	}
	if got := order(); got != "A B issue" {
		t.Errorf("once refused the order is %s", got)
	}
}
