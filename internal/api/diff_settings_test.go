package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTheLinesADiffFoldsAtComeFromTheSettings(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Anything"})
	if code, body := k.do("GET", "/api/tasks/"+task.ID+"/changes", ""); code != http.StatusOK || !strings.Contains(body, `"fold_lines":600`) {
		t.Errorf("by default = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"fold_lines":150}`); code != http.StatusOK || !strings.Contains(body, `"fold_lines":150`) {
		t.Errorf("setting 150 = %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/tasks/"+task.ID+"/changes", ""); !strings.Contains(body, `"fold_lines":150`) {
		t.Errorf("after setting 150 = %s", body)
	}
	if code, body := k.do("POST", "/api/settings", `{"fold_lines":0}`); code != http.StatusOK || !strings.Contains(body, `"fold_lines":0`) || k.s.Config.Get().Diff.FoldLines != -1 {
		t.Errorf("no limit = %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/settings", `{"fold_lines":600}`); code != http.StatusOK || k.s.Config.Get().Diff.FoldLines != 0 {
		t.Errorf("the default is kept as nothing written: %+v", k.s.Config.Get().Diff)
	}
	if code, _ := k.do("POST", "/api/settings", `{"fold_lines":-3}`); code != http.StatusBadRequest {
		t.Errorf("a negative number = %d", code)
	}
	if _, body := k.do("GET", "/api/tasks/"+task.ID+"/changes", ""); !strings.Contains(body, `"**/pnpm-lock.yaml"`) {
		t.Errorf("the generated files by default = %s", body)
	}
	if code, body := k.do("POST", "/api/settings", `{"generated":[" gen/** ",""]}`); code != http.StatusOK || !strings.Contains(body, `"generated":["gen/**"]`) {
		t.Errorf("setting the generated files = %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/tasks/"+task.ID+"/changes", ""); !strings.Contains(body, `"generated":["gen/**"]`) {
		t.Errorf("the changes after setting them = %s", body)
	}
	if code, _ := k.do("POST", "/api/settings", `{"generated":[]}`); code != http.StatusOK || k.s.Config.Get().Diff.Generated != nil {
		t.Errorf("an empty list goes back to the default: %+v", k.s.Config.Get().Diff)
	}
}

func TestThePullRequestChangesSayWhatToFold(t *testing.T) {
	k := setup(t)
	k.pair()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/web/pulls/4/files":
			w.Write([]byte(`[{"filename":"pnpm-lock.yaml","status":"modified","additions":1,"deletions":1,"patch":"@@ -1 +1 @@\n-a\n+b"}]`))
		case "/repos/acme/web/pulls/4/commits":
			w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	k.s.GitHubAPI = gh.URL
	k.do("POST", "/api/settings", `{"fold_lines":250,"generated":["**/*.lock.yaml","**/pnpm-lock.yaml"]}`)
	code, body := k.do("GET", "/api/pulls/acme/web/4/changes", "")
	if code != http.StatusOK || !strings.Contains(body, `"pnpm-lock.yaml"`) || !strings.Contains(body, `"fold_lines":250`) ||
		!strings.Contains(body, `"generated":["**/*.lock.yaml","**/pnpm-lock.yaml"]`) {
		t.Errorf("a pull request's changes = %d %s", code, body)
	}
}
