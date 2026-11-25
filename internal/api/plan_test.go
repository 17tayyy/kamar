package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func TestAComputerSaysWhatItsPlannerMade(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	heard := make(chan string, 1)
	k.s.OnPlanned = func(_ context.Context, id string) { heard <- id }
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix it\n\nIt is broken.", Machine: "desk", Plan: true})
	k.token = desk.Token
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, `"Plan":true`) {
		t.Fatalf("the computer got %s", body)
	}
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/planned", `{"text":"Fix it\n\n**Done when**\n- it works"}`); code != http.StatusOK {
		t.Fatalf("sending the planned task = %d %s", code, body)
	}
	select {
	case id := <-heard:
		if id != task.ID {
			t.Errorf("OnPlanned heard of %s", id)
		}
	case <-time.After(5 * time.Second):
		t.Error("OnPlanned heard of nothing")
	}
	if got, _ := k.s.Store.Get(task.ID); got.Text != "Fix it\n\n**Done when**\n- it works" {
		t.Errorf("the task says %q", got.Text)
	}
	if code, _ := k.do("POST", "/api/worker/tasks/"+task.ID+"/planned", `{"text":" "}`); code != http.StatusBadRequest {
		t.Errorf("an empty planned task = %d", code)
	}
}

func TestAComputerDoesNotGetATaskThatNoLongerHasToRun(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	k.token = desk.Token
	stale, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Catch up", Machine: "desk"})
	k.s.Store.Start(stale.ID)
	k.s.Store.Finish(stale.ID, store.Done, []byte(`{}`), "")
	k.s.Store.GoOnForKamar(stale.ID, "bring it up to date")
	next, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Next", Machine: "desk"})
	ended := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	var asked []string
	k.s.Stale = func(_ context.Context, t store.Task) bool {
		asked = append(asked, t.ID)
		if t.ID != stale.ID {
			return false
		}
		back, _ := k.s.Store.TakeBack(t.ID, t.Reply, ended)
		return back
	}
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":2}`)
	if strings.Contains(body, stale.ID) || !strings.Contains(body, next.ID) {
		t.Fatalf("the computer got %s", body)
	}
	if got, _ := k.s.Store.Get(stale.ID); got.State != store.Done || !got.Finished.Equal(ended) || got.Reply != "" {
		t.Errorf("the task given back is %s, finished %s, %q", got.State, got.Finished, got.Reply)
	}
	if len(asked) != 2 || asked[0] != stale.ID || asked[1] != next.ID {
		t.Errorf("asked of %v", asked)
	}
}
