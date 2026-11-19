package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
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
	os.WriteFile(filepath.Join(dir, "go-test.txt"), []byte("<script>alert(1)</script>\nok pager\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "load.log"), []byte("load 4.2\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.html"), []byte("<script>alert(1)</script>"), 0o600)
	os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(`{"organization_name":"Acme"}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "rows.csv"), []byte("a,b\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("a: b\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "shape.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), 0o600)
	os.WriteFile(filepath.Join(dir, "README"), []byte("no extension\n"), 0o600)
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
	for _, name := range []string{"go-test.txt", "load.log", "log.md", "notes.html", "events.jsonl", "rows.csv", "config.yaml", "shape.svg", "README"} {
		req, _ := http.NewRequest("GET", k.url+"/api/tasks/"+task.ID+"/evidence/1/"+name, nil)
		req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
		res, err := k.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/plain; charset=utf-8" ||
			res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
			t.Errorf("%s = %d %v", name, res.StatusCode, res.Header)
		}
	}
	req, _ = http.NewRequest("GET", k.url+"/api/tasks/"+task.ID+"/evidence/1/walk.webm", nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	req.Header.Set("Range", "bytes=2-4")
	if res, err := k.client.Do(req); err != nil || res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Type") != "video/webm" {
		t.Errorf("a part of the video = %v %v", res, err)
	} else {
		res.Body.Close()
	}
	for _, path := range []string{"/evidence/1/.hidden.txt", "/evidence/1/-x.txt", "/evidence/x/home.png", "/evidence/0/home.png", "/evidence/1/..png"} {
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
	if code != http.StatusOK || len(view.Rounds) != 1 || !view.Rounds[0].Tried || len(view.Rounds[0].Evidence) != 11 || len(view.Rounds[0].Dropped) != 1 {
		t.Fatalf("get_task = %d %s", code, got)
	}
	for _, e := range view.Rounds[0].Evidence {
		if want := map[string]string{"home.png": "image", "walk.webm": "video"}[e.Name]; e.Kind != want && (want != "" || e.Kind != "log") {
			t.Errorf("%s in get_task is a %s", e.Name, e.Kind)
		}
	}
	if e := view.Rounds[0].Evidence[4]; e.Name != "home.png" || e.Kind != "image" || e.URL != png {
		t.Errorf("the screenshot in get_task = %+v", e)
	}
	if k.s.Address() != "" || SavedAddress(k.s.Data) != "" {
		t.Errorf("kamar opened on this machine keeps its address: %q, saved %q", k.s.Address(), SavedAddress(k.s.Data))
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

func TestTheAddressOfKamarIsOneOthersReach(t *testing.T) {
	k := setup(t)
	k.pair()
	saved := filepath.Join(k.s.Data, "address")
	for _, host := range []string{"127.0.0.1:7473", "localhost:7473", "192.168.1.20:7473", "100.101.102.103", "pc-casa:7473", "kamar.local"} {
		k.do("GET", "/api/me", "", "Host", host)
		if _, err := os.Stat(saved); !os.IsNotExist(err) || k.s.Address() != "" {
			t.Fatalf("opened at %s, kamar keeps %q", host, k.s.Address())
		}
	}
	k.do("GET", "/api/me", "", "Host", "kamar.example.com")
	if k.s.Address() != "http://kamar.example.com" || SavedAddress(k.s.Data) != "http://kamar.example.com" {
		t.Fatalf("opened at a public address, kamar keeps %q, saved %q", k.s.Address(), SavedAddress(k.s.Data))
	}
	before, _ := os.Stat(saved)
	k.do("GET", "/api/me", "", "Host", "other.example.com")
	k.do("GET", "/api/me", "", "Host", "kamar.example.com")
	if after, _ := os.Stat(saved); !after.ModTime().Equal(before.ModTime()) || k.s.Address() != "http://kamar.example.com" {
		t.Errorf("each request rewrites the address: now %q", k.s.Address())
	}
	k.s.Config.Update(func(c *config.Config) error { c.Address = "https://kamar.bytay.example/"; return nil })
	if got := k.s.Address(); got != "https://kamar.bytay.example" {
		t.Errorf("with kamar.yaml's address, Address = %q", got)
	}
	if got := PublicAddress(k.s.Config, k.s.Data); got != "https://kamar.bytay.example" {
		t.Errorf("PublicAddress = %q", got)
	}
	for _, bad := range []string{"kamar.example.com", "https://kamar.example.com/tasks", "ftp://kamar.example.com"} {
		if err := k.s.Config.Update(func(c *config.Config) error { c.Address = bad; return nil }); err == nil {
			t.Errorf("kamar.yaml takes %q as its address", bad)
		}
	}
}
