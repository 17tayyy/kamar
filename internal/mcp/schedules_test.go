package mcp

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

func TestScheduledTasksAreMadeChangedAndRun(t *testing.T) {
	s, _ := world(t)
	monday := time.Date(2030, 3, 4, 8, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return monday }
	cfg := s.Config.Get()
	cfg.Strange.Zone = "UTC"
	s.Config = config.Fixed(cfg)
	var made scheduleView
	callOK(t, s, "add_schedule", `{"name":"Weekly review","repo":"api","task":"Review production","when":"week","days":["mon","fri","mon"],"at":"09:00","start":"ask"}`, &made)
	if made.Start != "ask" || !made.On || made.Next == nil || !made.Next.Equal(time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)) ||
		strings.Join(made.When.Days, ",") != "mon,fri" || made.WhenText != "every mon, fri at 09:00" {
		t.Fatalf("add_schedule = %+v", made)
	}
	for args, want := range map[string]string{
		`{"name":"x","repo":"api","task":"y","when":"week","at":"09:00"}`:                  "days of the week",
		`{"name":"x","repo":"api","task":"y","when":"every","every":"5m"}`:                 "6h or 2d",
		`{"name":"x","repo":"nope","task":"y","when":"every","every":"1d"}`:                "not one of kamar's repositories",
		`{"name":"","repo":"api","task":"y","when":"every","every":"1d"}`:                  "name",
		`{"name":"x","repo":"api","task":"y","when":"every","every":"1d","start":"later"}`: "auto or ask",
	} {
		if text, failed := call(t, s, "add_schedule", args); !failed || !strings.Contains(text, want) {
			t.Errorf("add_schedule %s: %q, want %q", args, text, want)
		}
	}

	var edited scheduleView
	callOK(t, s, "edit_schedule", `{"id":"weekly review","when":"every","every":"2d"}`, &edited)
	if edited.When.At != "" || len(edited.When.Days) != 0 || edited.Next == nil || !edited.Next.Equal(monday.Add(48*time.Hour)) || edited.Name != "Weekly review" {
		t.Fatalf("edit_schedule to every 2 days = %+v", edited)
	}
	var off scheduleView
	callOK(t, s, "switch_schedule", fmt.Sprintf(`{"id":%q,"on":false}`, made.ID), &off)
	if off.On || off.Next != nil {
		t.Fatalf("switched off = %+v", off)
	}

	var ran struct {
		Run runView `json:"run"`
	}
	callOK(t, s, "run_schedule", fmt.Sprintf(`{"id":%q}`, made.ID[:4]), &ran)
	if ran.Run.Task == "" || ran.Run.By != store.ByHand || ran.Run.State != "backlog" {
		t.Fatalf("run_schedule while off = %+v", ran.Run)
	}
	var st statusView
	callOK(t, s, "status", `{}`, &st)
	if len(st.Asking) != 1 || st.Asking[0].ID != ran.Run.Task || st.Asking[0].Start != "ask" || st.Asking[0].Scheduled == nil || st.Asking[0].Scheduled.Name != "Weekly review" {
		t.Fatalf("the status asks for the OK of %+v", st.Asking)
	}
	ran.Run = runView{}
	callOK(t, s, "run_schedule", fmt.Sprintf(`{"id":%q}`, made.ID), &ran)
	if ran.Run.Task != "" || !strings.Contains(ran.Run.Skipped, "backlog still") {
		t.Fatalf("run again while its task waits = %+v", ran.Run)
	}

	var started map[string]any
	callOK(t, s, "start_task", fmt.Sprintf(`{"id":%q,"machine":"server"}`, st.Asking[0].ID), &started)
	st = statusView{}
	callOK(t, s, "status", `{}`, &st)
	if len(st.Asking) != 0 {
		t.Fatalf("once started it still asks: %+v", st.Asking)
	}
	var whole scheduleView
	callOK(t, s, "get_schedule", fmt.Sprintf(`{"id":%q}`, made.ID), &whole)
	if len(whole.Runs) != 2 || whole.Runs[0].Skipped == "" || whole.Runs[1].State != "queued" || whole.Last == nil || whole.Last.Skipped == "" {
		t.Fatalf("its history = %+v", whole.Runs)
	}
	var list []scheduleView
	callOK(t, s, "list_schedules", `{}`, &list)
	if len(list) != 1 || list[0].Runs != nil || list[0].Last == nil {
		t.Fatalf("list_schedules = %+v", list)
	}
	callOK(t, s, "delete_schedule", fmt.Sprintf(`{"id":%q}`, made.ID), &started)
	callOK(t, s, "list_schedules", `{}`, &list)
	if len(list) != 0 {
		t.Fatalf("after delete_schedule: %+v", list)
	}
	if task, err := s.Store.Get(whole.Runs[1].Task); err != nil || task.State != store.Queued {
		t.Fatalf("the task it made went with it: %+v, %v", task, err)
	}
}

func TestAScheduledTaskOfReportMakesTasksThatEndWithTheirReport(t *testing.T) {
	s, _ := world(t)
	var made scheduleView
	callOK(t, s, "add_schedule", `{"name":"Weekly review","repo":"api","task":"Review production","when":"every","every":"1d","report":true}`, &made)
	if !made.Report {
		t.Fatalf("add_schedule = %+v", made)
	}
	var ran struct {
		Run runView `json:"run"`
	}
	callOK(t, s, "run_schedule", fmt.Sprintf(`{"id":%q}`, made.ID), &ran)
	task, err := s.Store.Get(ran.Run.Task)
	if err != nil || !task.ReportOnly || task.WantsPR || len(task.Gates) != 0 {
		t.Fatalf("its task = %+v, %v", task, err)
	}
	var edited scheduleView
	callOK(t, s, "edit_schedule", fmt.Sprintf(`{"id":%q,"report":false}`, made.ID), &edited)
	if edited.Report {
		t.Fatalf("edit_schedule = %+v", edited)
	}
}

func TestTwoEditsAtOnceOfDifferentThingsAreBothKept(t *testing.T) {
	s, _ := world(t)
	var sc scheduleView
	var g guardView
	callOK(t, s, "add_schedule", `{"name":"Weekly review","repo":"api","task":"Review production","when":"week","days":["mon"],"at":"09:00"}`, &sc)
	callOK(t, s, "add_guard", `{"name":"Red main","kind":"ci"}`, &g)
	for i := range 20 {
		edits := map[string]string{
			fmt.Sprintf(`{"id":%q,"name":"Name %d"}`, sc.ID, i):                     "edit_schedule",
			fmt.Sprintf(`{"id":%q,"task":"Task %d"}`, sc.ID, i):                     "edit_schedule",
			fmt.Sprintf(`{"id":%q,"when":"week","at":"10:%02d"}`, sc.ID, i):         "edit_schedule",
			fmt.Sprintf(`{"id":%q,"name":"Name %d"}`, g.ID, i):                      "edit_guard",
			fmt.Sprintf(`{"id":%q,"cap":%d}`, g.ID, i%store.MaxGuardCap+1):          "edit_guard",
			fmt.Sprintf(`{"id":%q,"start":%q}`, g.ID, []string{"ask", "auto"}[i%2]): "edit_guard",
		}
		var all sync.WaitGroup
		for args, tool := range edits {
			all.Go(func() {
				if text, failed := call(t, s, tool, args); failed {
					t.Errorf("%s %s: %s", tool, args, text)
				}
			})
		}
		all.Wait()
		now, _ := s.Store.GetSchedule(sc.ID)
		if now.Name != fmt.Sprintf("Name %d", i) || now.Text != fmt.Sprintf("Task %d", i) || now.When.At != fmt.Sprintf("10:%02d", i) {
			t.Fatalf("round %d left the scheduled task as %+v", i, now)
		}
		is, _ := s.Store.GetGuard(g.ID)
		if is.Name != fmt.Sprintf("Name %d", i) || is.Cap != i%store.MaxGuardCap+1 || string(is.Start) != []string{"ask", "auto"}[i%2] {
			t.Fatalf("round %d left the guard as %+v", i, is)
		}
	}
	for _, args := range []string{`{"id":"` + g.ID + `","cap":0}`, `{"id":"` + g.ID + `","cap":21}`} {
		if text, failed := call(t, s, "edit_guard", args); !failed || !strings.Contains(text, "1 to 20 tasks") {
			t.Errorf("edit_guard %s: %q", args, text)
		}
	}
}
