package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTheToolsPauseAndResumeOneComputer(t *testing.T) {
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
	task, err := s.Store.Add(store.Task{Source: "/code/api", Text: "One", Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	var out machineState
	callOK(t, s, "pause_machine", `{"machine":"Desk","stop":true,"for":"1h"}`, &out)
	if out.Machine != "desk" || out.Paused == nil || !out.Paused.Stop || out.Paused.Until.IsZero() || !strings.Contains(out.Note, "desk is paused until ") {
		t.Fatalf("pause_machine = %+v", out)
	}
	var st struct {
		Paused []pausedLine `json:"paused_computers"`
	}
	callOK(t, s, "status", `{}`, &st)
	if len(st.Paused) != 1 || st.Paused[0].Machine != "desk" || !st.Paused[0].Stop {
		t.Errorf("status says %+v", st.Paused)
	}
	var got struct {
		Why string `json:"why"`
	}
	callOK(t, s, "get_task", `{"id":"`+task.ID+`","short":true}`, &got)
	if !strings.Contains(got.Why, "desk is paused") {
		t.Errorf("its task waits for %q", got.Why)
	}
	out = machineState{}
	callOK(t, s, "resume_machine", `{"machine":"desk"}`, &out)
	if _, paused, _ := s.Store.MachinePaused("desk", time.Now()); paused || out.Paused != nil || out.Note != "desk takes tasks again" {
		t.Errorf("resume_machine = %+v", out)
	}
	for args, want := range map[string]string{
		`{"machine":"nowhere"}`:                             "no computer named",
		`{"machine":"server"}`:                              "whole queue",
		`{"machine":"any"}`:                                 "whole queue",
		`{"machine":"desk","for":"soon"}`:                   "not how long",
		`{"machine":"desk","for":"1h","until":"tomorrow"}`:  "not both",
		`{"machine":"desk","until":"2020-01-02T15:04:05Z"}`: "over already",
	} {
		if text, failed := call(t, s, "pause_machine", args); !failed || !strings.Contains(text, want) {
			t.Errorf("pause_machine %s = %q", args, text)
		}
	}
}

func TestWhenAPauseEnds(t *testing.T) {
	zone := time.FixedZone("there", 3600)
	now := time.Date(2026, 1, 31, 18, 0, 0, 0, zone)
	for _, c := range []struct {
		lasts, until string
		want         time.Time
	}{
		{"", "", time.Time{}},
		{"1h", "", now.Add(time.Hour)},
		{"", "tomorrow", time.Date(2026, 2, 1, 8, 0, 0, 0, zone)},
		{"", "18:30", time.Date(2026, 1, 31, 18, 30, 0, 0, zone)},
		{"", "09:15", time.Date(2026, 2, 1, 9, 15, 0, 0, zone)},
		{"", "2026-02-03T10:00:00Z", time.Date(2026, 2, 3, 10, 0, 0, 0, time.UTC)},
	} {
		if got, err := PauseUntil(now, c.lasts, c.until); err != nil || !got.Equal(c.want) {
			t.Errorf("for %q until %q = %s, %v", c.lasts, c.until, got, err)
		}
	}
}
