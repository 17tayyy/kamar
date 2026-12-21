package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func TestAComputerReadsTheOtherWorkOnTheFilesOfItsTask(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix it", Machine: "desk", WantsPR: true})
	if err := k.s.Store.SavePull(store.Pull{Repo: repoName(t.Context(), "/code/api"), Pull: github.Pull{Number: 8, Title: "Pager", State: "open"},
		Files: []github.File{{Path: "a.go"}, {Path: "b.go"}}}); err != nil {
		t.Fatal(err)
	}
	path := "/api/worker/tasks/" + task.ID + "/overlaps"
	if code, _ := k.do("GET", path, ""); code != http.StatusForbidden {
		t.Errorf("a device that does not run it got %d", code)
	}
	k.token = desk.Token
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, task.ID) {
		t.Fatalf("the computer got %s", body)
	}
	// The pull request is written once the task finished, with what it changed.
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/finish", `{"state":"done","report":{"ID":"`+task.ID+`","Changes":[{"path":"b.go"}]}}`); code != http.StatusOK {
		t.Fatalf("finishing = %d %s", code, body)
	}
	code, body := k.do("GET", path, "")
	var got struct{ Overlaps []factory.Overlap }
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK {
		t.Fatalf("the overlaps = %d %s", code, body)
	}
	if len(got.Overlaps) != 1 || got.Overlaps[0].Pull != 8 || len(got.Overlaps[0].Files) != 1 || got.Overlaps[0].Files[0] != "b.go" {
		t.Errorf("the overlaps = %s", body)
	}
}
