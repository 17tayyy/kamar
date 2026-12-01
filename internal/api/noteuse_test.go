package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
)

func TestTheUtilityOfTheNotesIsSetInSettings(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/settings", ""); code != http.StatusOK ||
		!strings.Contains(body, `"note_use":{"unused_weeks":4,"repeat_score":100,"half_life_weeks":8,"search_weight":0.2,"search_off":false,"ignored_after":3}`) {
		t.Fatalf("the defaults: %d %s", code, body)
	}
	for _, bad := range []string{`"search_weight":0.9`, `"half_life_weeks":200`, `"repeat_score":600`, `"ignored_after":-1`} {
		if code, body := k.do("POST", "/api/settings", `{"note_use":{"unused_weeks":4,`+bad+`}}`); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", bad, code, body)
		}
	}
	if code, body := k.do("POST", "/api/settings", `{"note_use":{"unused_weeks":4,"repeat_score":8}}`); code != http.StatusOK {
		t.Fatalf("the fields of before alone, with a score of the search before BM25: %d %s", code, body)
	}
	if u := k.s.Config.Get().NoteUse; u != (config.NoteUse{}) {
		t.Errorf("the defaults reached kamar.yaml: %+v", u)
	}
	if code, body := k.do("POST", "/api/settings", `{"note_use":{"unused_weeks":4,"repeat_score":120,"half_life_weeks":4,"search_weight":0.1,"search_off":true,"ignored_after":5}}`); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	if u := k.s.Config.Get().NoteUse; u != (config.NoteUse{RepeatScore: 120, HalfLifeWeeks: 4, SearchWeight: 0.1, SearchOff: true, IgnoredAfter: 5}) || u.Weight() != 0 {
		t.Errorf("kamar.yaml has %+v", u)
	}
	if code, body := k.do("GET", "/api/brain/utility", ""); code != http.StatusOK || !strings.Contains(body, `"weight":0`) {
		t.Errorf("the utilities with the search off: %d %s", code, body)
	}
}
