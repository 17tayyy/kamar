package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestHowManyNotesATaskLearnsIsASetting(t *testing.T) {
	k := setup(t)
	k.pair()
	most := func() int {
		t.Helper()
		_, body := k.do("GET", "/api/settings", "")
		var v settingsView
		json.Unmarshal([]byte(body), &v)
		return v.LearnNotes
	}
	if n := most(); n != 3 {
		t.Errorf("by default: %d", n)
	}
	if code, body := k.do("POST", "/api/settings", `{"learn_notes":5}`); code != 200 {
		t.Fatalf("setting it: %d %s", code, body)
	}
	if n := most(); n != 5 || k.s.Config.Get().LearnsNotes() != 5 {
		t.Errorf("after setting it: %d", n)
	}
	if yaml, _ := os.ReadFile(k.s.Config.Path()); !strings.Contains(string(yaml), "learn_notes: 5") {
		t.Errorf("kamar.yaml does not say it:\n%s", yaml)
	}
	for _, bad := range []string{`{"learn_notes":0}`, `{"learn_notes":11}`} {
		if code, _ := k.do("POST", "/api/settings", bad); code != 400 {
			t.Errorf("%s was taken: %d", bad, code)
		}
	}
	k.do("POST", "/api/settings", `{"learn_notes":3}`)
	if yaml, _ := os.ReadFile(k.s.Config.Path()); strings.Contains(string(yaml), "learn_notes") {
		t.Errorf("the default is written down:\n%s", yaml)
	}
}
