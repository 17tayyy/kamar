package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheEvidenceOfATaskIsServedOnlyToAPairedDevice(t *testing.T) {
	k := setup(t)
	k.s.Tools.Data, k.s.Tools.Address = k.s.Data, k.s.Address
	task, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix the pager"})
	if err != nil {
		t.Fatal(err)
	}
	report, _ := json.Marshal(factory.Report{ID: task.ID, Commits: []string{"fix"},
		Rounds: []factory.Round{{Number: 1, Tried: true, Verified: "paged twice", Dropped: []string{"trace.zip: only png…"}}}})
	k.s.Store.Finish(task.ID, store.Done, report, "")
	dir := factory.EvidenceDir(k.s.Data, task.ID, 1)
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "home.png"), []byte("\x89PNG fake"), 0o600)
	os.WriteFile(filepath.Join(dir, "walk.webm"), []byte("0123456789"), 0o600)
	os.WriteFile(filepath.Join(dir, "log.md"), []byte("# Log\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("no"), 0o600)
	png := "/api/tasks/" + task.ID + "/evidence/1/home.png"

	if code, _ := k.do("GET", png, ""); code != http.StatusUnauthorized {
		t.Errorf("the evidence without a session = %d", code)
	}
	k.token = "not-a-token"
	if code, _ := k.do("GET", png, ""); code != http.StatusUnauthorized {
		t.Errorf("the evidence with a session that is not one = %d", code)
	}
	k.pair()
	req, _ := http.NewRequest("GET", k.url+png, nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	res, err := k.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || string(body) != "\x89PNG fake" || res.Header.Get("Content-Type") != "image/png" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the screenshot = %d %q %v", res.StatusCode, body, res.Header)
	}
	req, _ = http.NewRequest("GET", k.url+"/api/tasks/"+task.ID+"/evidence/1/walk.webm", nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	req.Header.Set("Range", "bytes=2-4")
	if res, err := k.client.Do(req); err != nil || res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Type") != "video/webm" {
		t.Errorf("a part of the video = %v %v", res, err)
	} else {
		res.Body.Close()
	}
	for _, path := range []string{"/evidence/1/notes.txt", "/evidence/x/home.png", "/evidence/0/home.png", "/evidence/1/..png"} {
		if code, _ := k.do("GET", "/api/tasks/"+task.ID+path, ""); code != http.StatusBadRequest {
			t.Errorf("%s = %d", path, code)
		}
	}
	if code, _ := k.do("GET", "/api/tasks/"+task.ID+"/evidence/1/gone.png", ""); code != http.StatusNotFound {
		t.Errorf("evidence that is not there = %d", code)
	}

	code, got := k.do("GET", "/api/tasks/"+task.ID, "")
	var view struct {
		Rounds []struct {
			Tried    bool
			Evidence []struct{ Name, Kind, URL string }
			Dropped  []string `json:"evidence_dropped"`
		}
	}
	json.Unmarshal([]byte(got), &view)
	if code != http.StatusOK || len(view.Rounds) != 1 || !view.Rounds[0].Tried || len(view.Rounds[0].Evidence) != 3 || len(view.Rounds[0].Dropped) != 1 {
		t.Fatalf("get_task = %d %s", code, got)
	}
	if e := view.Rounds[0].Evidence[0]; e.Name != "home.png" || e.Kind != "image" || e.URL != k.url+png {
		t.Errorf("the screenshot in get_task = %+v", e)
	}
	if !strings.HasPrefix(k.s.Address(), "http://127.0.0.1:") || SavedAddress(k.s.Data) != k.s.Address() {
		t.Errorf("the address = %q, saved %q", k.s.Address(), SavedAddress(k.s.Data))
	}
}

func TestOnlyTheComputerRunningATaskSendsItsEvidence(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix the pager", Machine: "desk"})
	path := "/api/worker/tasks/" + task.ID + "/evidence/1/home.png"
	if code, _ := k.do("POST", path, "png", "Content-Type", "application/octet-stream"); code != http.StatusForbidden {
		t.Errorf("evidence from a device that does not run the task = %d", code)
	}
	k.token = ""
	if code, _ := k.do("POST", path, "png", "Content-Type", "application/octet-stream"); code != http.StatusUnauthorized {
		t.Errorf("evidence without a session = %d", code)
	}
	if _, err := os.Stat(factory.EvidenceDir(k.s.Data, task.ID, 1)); !os.IsNotExist(err) {
		t.Errorf("the server kept evidence it should not have: %v", err)
	}
}
