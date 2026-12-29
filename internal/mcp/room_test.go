package mcp

import (
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheToolsSayWhichComputerHasNoRoomAlsoAsItIsResumed(t *testing.T) {
	s, _ := world(t)
	d, _, err := s.Store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	has := func(free int64) {
		t.Helper()
		if _, _, err := s.Store.SetRoom("desk", &disk.Space{Total: 147 << 30, Free: free << 30}); err != nil {
			t.Fatal(err)
		}
	}
	has(5)
	task, err := s.Store.Add(store.Task{Source: "/code/api", Text: "One", Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		NoRoom []noRoomLine `json:"computers_without_room"`
	}
	callOK(t, s, "status", `{}`, &st)
	if len(st.NoRoom) != 1 || st.NoRoom[0].Machine != "desk" || st.NoRoom[0].Free != 5<<30 || st.NoRoom[0].Enough != 12<<30 {
		t.Errorf("status says %+v", st.NoRoom)
	}
	var got struct {
		Why string `json:"why"`
	}
	callOK(t, s, "get_task", `{"id":"`+task.ID+`","short":true}`, &got)
	if !strings.Contains(got.Why, "the disk of desk has no room") {
		t.Errorf("its task waits for %q", got.Why)
	}
	callOK(t, s, "pause_machine", `{"machine":"desk"}`, &machineState{})
	callOK(t, s, "get_task", `{"id":"`+task.ID+`","short":true}`, &got)
	if !strings.Contains(got.Why, "desk is paused") {
		t.Errorf("paused too, its task waits for %q", got.Why)
	}
	var out machineState
	callOK(t, s, "resume_machine", `{"machine":"desk"}`, &out)
	if !strings.Contains(out.Note, "still starts no task") || !strings.Contains(out.Note, "its disk has no room: 5.0 GB left of the 147.0 GB") || !strings.Contains(out.Note, "with 12.0 GB") {
		t.Errorf("resumed with no room, it says %q", out.Note)
	}
	has(60)
	st.NoRoom = nil
	callOK(t, s, "status", `{}`, &st)
	if len(st.NoRoom) != 0 {
		t.Errorf("with room again, status says %+v", st.NoRoom)
	}
}
