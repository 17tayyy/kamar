package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestAComputerKeepsKamarsTextOfAPullRequestUnlessItsTaskRuns(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix it", Machine: "desk", WantsPR: true})
	k.token = desk.Token
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, task.ID) {
		t.Fatalf("the computer got %s", body)
	}
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/finish", `{"state":"done","report":{"ID":"`+task.ID+`","Why":""}}`); code != http.StatusOK {
		t.Fatalf("finishing = %d %s", code, body)
	}
	prText := func() string {
		t.Helper()
		got, _ := k.s.Store.Get(task.ID)
		var r struct{ ID, PRText string }
		if err := json.Unmarshal(got.Report, &r); err != nil || r.ID != task.ID {
			t.Fatalf("the report = %s, %v", got.Report, err)
		}
		return r.PRText
	}
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/prtext", `{"text":"Fix it"}`); code != http.StatusOK {
		t.Fatalf("keeping kamar's text = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.State != store.Done || prText() != "Fix it" {
		t.Errorf("after keeping it: %s, %q", got.State, prText())
	}
	// The user has it go on while its pull request is published: the text is kept, and so are the task's state and
	// the user's answer.
	if err := k.s.Store.Answer(task.ID, "Also the README."); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/prtext", `{"text":"Other"}`); code != http.StatusOK {
		t.Fatalf("keeping kamar's text again = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.State != store.Queued || got.Reply != "Also the README." || prText() != "Other" {
		t.Errorf("a task that went on: %s, reply %q, text %q", got.State, got.Reply, prText())
	}
	// Once it runs again, its run owns its report.
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, task.ID) {
		t.Fatalf("the computer got %s", body)
	}
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/prtext", `{"text":"Third"}`); code != http.StatusOK {
		t.Fatalf("keeping kamar's text of a running task = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.State != store.Running || prText() != "Other" {
		t.Errorf("a running task: %s, text %q", got.State, prText())
	}
}
