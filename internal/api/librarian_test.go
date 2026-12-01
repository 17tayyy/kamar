package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

func TestTheLibrarianIsSetInSettingsAndRunsWhenTheUserAsks(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/settings", ""); code != http.StatusOK ||
		!strings.Contains(body, `"librarian":{"on":true,"at":"04:00","notes_per_day":20,"idle_weeks":8}`) {
		t.Fatalf("the defaults: %d %s", code, body)
	}
	for _, bad := range []string{`"at":"25:00"`, `"notes_per_day":500`, `"idle_weeks":1`} {
		if code, body := k.do("POST", "/api/settings", `{"librarian":{"on":true,`+bad+`}}`); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", bad, code, body)
		}
	}
	if code, body := k.do("POST", "/api/settings", `{"librarian":{"on":true,"at":"04:00","notes_per_day":20,"idle_weeks":8}}`); code != http.StatusOK {
		t.Fatalf("the defaults saved: %d %s", code, body)
	}
	if l := k.s.Config.Get().Librarian; l != (config.Librarian{}) {
		t.Errorf("the defaults reached kamar.yaml: %+v", l)
	}
	if code, body := k.do("POST", "/api/settings", `{"librarian":{"on":false,"at":"06:30","notes_per_day":5,"idle_weeks":12}}`); code != http.StatusOK {
		t.Fatalf("saving: %d %s", code, body)
	}
	if l := k.s.Config.Get().Librarian; l != (config.Librarian{Off: true, At: "06:30", NotesPerDay: 5, IdleWeeks: 12}) {
		t.Errorf("kamar.yaml has %+v", l)
	}
	if code, body := k.do("GET", "/api/brain/librarian", ""); code != http.StatusOK || !strings.Contains(body, `"on":false,"at":"06:30"`) ||
		strings.Contains(body, `"next"`) || !strings.Contains(body, `"runs":[]`) {
		t.Errorf("the librarian while off: %d %s", code, body)
	}

	if code, body := k.do("POST", "/api/brain/librarian", "{}"); code != http.StatusAccepted || !strings.Contains(body, `"working":true`) {
		t.Fatalf("running it: %d %s", code, body)
	}
	var l librarianView
	for deadline := time.Now().Add(10 * time.Second); ; {
		_, body := k.do("GET", "/api/brain/librarian", "")
		if err := json.Unmarshal([]byte(body), &l); err != nil {
			t.Fatal(err)
		}
		if !l.Working && len(l.Runs) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the librarian never ended: %s", body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if l.Runs[0].By != "hand" {
		t.Errorf("the run = %+v", l.Runs[0])
	}
	if code, body := k.do("POST", "/api/brain/librarian/undo", `{"at":"2020-01-01T00:00:00Z"}`); code != http.StatusNotFound {
		t.Errorf("undoing a run there was not: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/brain/librarian/undo", `{"at":"`+l.Runs[0].At.Format(time.RFC3339Nano)+`"}`); code != http.StatusOK || !strings.Contains(body, `"undone"`) {
		t.Errorf("undoing the run: %d %s", code, body)
	}
}
