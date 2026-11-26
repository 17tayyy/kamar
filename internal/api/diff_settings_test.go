package api

import (
	"net/http"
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
