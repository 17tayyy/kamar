package mcp

import (
	"fmt"
	"strings"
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
