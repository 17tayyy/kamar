package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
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
	// One that runs is on no pull request yet: a public one does not say it.
	other, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Tidy src/b.go and b.go", WantsPR: true})
	if err := k.s.Store.Start(other.ID); err != nil {
		t.Fatal(err)
	}
	if _, body := k.do("GET", path, ""); !strings.Contains(body, other.ID) {
		t.Errorf("with a task at work = %s", body)
	}
	if code, body := k.do("GET", path+"?public=1", ""); code != http.StatusOK || strings.Contains(body, other.ID) || !strings.Contains(body, `"pull":8`) {
		t.Errorf("for a public pull request = %d %s", code, body)
	}
}

func TestTryingATaskAgainSaysTheOtherWorkOnItsFiles(t *testing.T) {
	k := setup(t)
	k.pair()
	task, err := k.s.Store.Add(store.Task{Source: "https://github.com/acme/api.git", Text: "Wait between the tries of internal/retry.go", State: store.Backlog})
	if err != nil {
		t.Fatal(err)
	}
	// The pull request of the attempt before.
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task.ID, Pull: github.Pull{Number: 7, Title: "Wait", State: "open"},
		Files: []github.File{{Path: "internal/retry.go"}}}); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/duplicate", `{"start":true}`); code != 201 ||
		!strings.Contains(body, `"overlaps":[{"pull":7,"title":"Wait","files":["internal/retry.go"]}]`) {
		t.Errorf("trying it again = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/duplicate", `{}`); code != 201 || strings.Contains(body, "overlaps") {
		t.Errorf("a copy left in the backlog = %d %s", code, body)
	}
}

func TestTryingATaskAgainCountsTheFilesOfTheAttemptBefore(t *testing.T) {
	k := setup(t)
	k.pair()
	attempt := func(text, changed string) store.Task {
		t.Helper()
		task, err := k.s.Store.Add(store.Task{Source: "https://github.com/acme/api.git", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		report, _ := json.Marshal(factory.Report{Changes: []repo.Change{{Path: changed}}})
		if err := k.s.Store.Finish(task.ID, store.Done, report, ""); err != nil {
			t.Fatal(err)
		}
		return task
	}
	pull := func(number int, title, task, file string) {
		t.Helper()
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Pull: github.Pull{Number: number, Title: title, State: "open"},
			Files: []github.File{{Path: file}}}); err != nil {
			t.Fatal(err)
		}
	}
	// Neither text names a file: one has its pull request open, and the other only its report says what it touched.
	open, unpublished := attempt("Greet in Spanish", "greet.go"), attempt("Say goodbye", "bye.go")
	pull(7, "Greet in Spanish", open.ID, "greet.go")
	pull(8, "Wave", "", "bye.go")
	for id, want := range map[string]string{
		open.ID:        `"overlaps":[{"pull":7,"title":"Greet in Spanish","files":["greet.go"]}]`,
		unpublished.ID: `"overlaps":[{"pull":8,"title":"Wave","files":["bye.go"]}]`,
	} {
		if code, body := k.do("POST", "/api/tasks/"+id+"/duplicate", `{"start":true}`); code != 201 || !strings.Contains(body, want) {
			t.Errorf("trying it again = %d %s, want %s", code, body, want)
		}
	}
}
