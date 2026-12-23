package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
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

// The hour a pause ends is the user's, whatever the time zone of the server, and so is the one its note says.
func TestAPauseEndsByTheUsersClock(t *testing.T) {
	s, _ := world(t)
	d, _, err := s.Store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	// Fourteen hours ahead of UTC, where no server runs.
	const zone = "Pacific/Kiritimati"
	s.Config = config.Fixed(config.Config{Strange: config.Strange{Zone: zone}})
	there, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	inAnHour := time.Now().Add(time.Hour).Truncate(time.Minute)
	for until, want := range map[string]string{
		"18:30":                             "18:30",
		"tomorrow":                          "08:00",
		inAnHour.UTC().Format(time.RFC3339): inAnHour.In(there).Format("15:04"),
	} {
		var out machineState
		callOK(t, s, "pause_machine", `{"machine":"desk","until":"`+until+`"}`, &out)
		if got := out.Paused.Until.In(there); got.Format("15:04") != want || !strings.Contains(out.Note, got.Format("Mon 2 Jan 15:04")) {
			t.Errorf("until %s it is paused until %s for the user, and says %q", until, got, out.Note)
		}
	}
}

// Its computer went off with a task at work and is on again, but paused: what the task waits for is the user.
func TestATaskCutOnAPausedComputerWaitsForItToBeResumed(t *testing.T) {
	s, _ := world(t)
	d, _, err := s.Store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "One", Machine: "desk"})
	if got, ok, err := s.Store.ClaimFor("desk", d.ID); !ok || err != nil || got.ID != task.ID {
		t.Fatalf("the desk took %+v, %v", got, err)
	}
	if err := s.Store.Progress(task.ID, json.RawMessage(`{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Store.Lapse(-time.Second); n != 1 || err != nil {
		t.Fatalf("Lapse = %d, %v", n, err)
	}
	why := func() (string, bool) {
		t.Helper()
		var got struct {
			Why         string `json:"why"`
			BackInQueue bool   `json:"back_in_queue"`
		}
		callOK(t, s, "get_task", `{"id":"`+task.ID+`","short":true}`, &got)
		return got.Why, got.BackInQueue
	}
	if got, back := why(); !back || !strings.Contains(got, "once that computer answers again") {
		t.Fatalf("cut, it waits for %q, back in the queue %v", got, back)
	}
	callOK(t, s, "pause_machine", `{"machine":"desk"}`, &machineState{})
	if got, back := why(); !back || !strings.Contains(got, "once it is resumed") || strings.Contains(got, "answers again") {
		t.Errorf("on a paused computer it waits for %q, back in the queue %v", got, back)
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
