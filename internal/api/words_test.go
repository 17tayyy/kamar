package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestCorrectingForgettingAndRecoveringANoteThroughTheAPI(t *testing.T) {
	k := setup(t)
	k.pair()
	b := memory.Brain{Store: k.s.Store}
	for _, n := range []string{deploy, pager} {
		if _, err := b.Create("acme", []byte(n), "PC"); err != nil {
			t.Fatal(err)
		}
	}
	call := func(method, path, body string, want int) map[string]any {
		t.Helper()
		code, got := k.do(method, path, body)
		if code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, code, want, got)
		}
		out := map[string]any{}
		json.Unmarshal([]byte(got), &out)
		return out
	}
	said := func(ref string) map[string]any {
		t.Helper()
		all := call("GET", "/api/wong/words?path="+ref, "", 200)["words"].([]any)
		if len(all) == 0 {
			return nil
		}
		return all[0].(map[string]any)
	}
	action := func() string {
		t.Helper()
		last := call("GET", "/api/wong/changes", "", 200)["changes"].([]any)[0].(map[string]any)
		return last["action"].(string) + " " + last["name"].(string)
	}
	before, _ := k.s.Store.Version()
	call("POST", "/api/wong/notes/correct", `{"path":"deploy","text":"By hand, not through the pipeline."}`, 200)
	if got := said("deploy"); got["said"] != "By hand, not through the pipeline." || got["state"] != store.WordsWaiting || got["at"] == "" || got["kind"] != store.Corrected {
		t.Errorf("what the user said = %v", got)
	}
	if after, _ := k.s.Store.Version(); after == before {
		t.Error("the open apps do not hear of the correction")
	}
	if got := action(); got != "corrected deploy" {
		t.Errorf("the history says %q", got)
	}
	w, _ := k.s.Store.WordsOn("projects/acme/deploy.md")
	before, _ = k.s.Store.Version()
	k.s.Store.SetRewriting(w.ID, store.WordsRewriting, "", 0, w.Next)
	if err := b.RewriteCorrected("librarian", *w, w.Sha, memory.Rewritten{Description: "By hand", Body: "By hand.", Kind: "preference"}); err != nil {
		t.Fatal(err)
	}
	if after, _ := k.s.Store.Version(); after == before {
		t.Error("the open apps do not hear that the rewriting ended")
	}
	if got := action(); got != "rewritten deploy" || said("deploy")["state"] != store.WordsDone {
		t.Errorf("once rewritten the history says %q, and it is %v", got, said("deploy"))
	}
	call("POST", "/api/wong/notes/undo-correction", `{"path":"deploy"}`, 200)
	if f, _ := k.s.Store.BrainFile("projects/acme/deploy.md"); string(f.Content) != deploy || said("deploy") != nil {
		t.Errorf("undone =\n%s", f.Content)
	}

	op := call("POST", "/api/wong/notes/forget", `{"path":"deploy"}`, 200)["op"].(string)
	if got := action(); got != "forgotten deploy" || said("deploy")["kind"] != store.Forgotten {
		t.Errorf("once forgotten the history says %q, and it is %v", got, said("deploy"))
	}
	if _, body := k.do("GET", "/api/wong/note?path=pager", ""); strings.Contains(body, "[[deploy]]") || strings.Contains(body, `"action":"forgotten"`) {
		t.Errorf("the note that linked to it = %s", body)
	}
	call("POST", "/api/wong/notes/recover", `{"path":"deploy"}`, 200)
	if got := action(); got != "recovered deploy" || said("deploy") != nil {
		t.Errorf("once recovered the history says %q, and it is %v", got, said("deploy"))
	}
	if f, _ := k.s.Store.BrainFile("projects/acme/pager.md"); !strings.Contains(string(f.Content), "See [[deploy]]") {
		t.Errorf("its link did not come back:\n%s", f.Content)
	}
	call("POST", "/api/wong/ops/"+op+"/undo", "{}", 409)
	call("POST", "/api/wong/notes/recover", `{"path":"deploy"}`, 404)
	call("POST", "/api/wong/notes/correct", `{"path":"deploy","text":" "}`, 422)
	call("POST", "/api/wong/notes/correct", `{"path":"nowhere","text":"x"}`, 404)
}
