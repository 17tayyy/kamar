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
