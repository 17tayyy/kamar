package reason

import (
	"strings"
	"testing"
)

func TestWordsSayOnlyWhatKamarKnows(t *testing.T) {
	for _, c := range []struct {
		text   string
		es, en string
	}{
		{"the gates still fail after 3 rounds: test, lint", "las comprobaciones siguen fallando tras 3 rondas: test, lint", "the gates still fail after 3 rounds: test, lint"},
		{"exec: \"agent\": a very long error of a program", "", ""},
		{"", "", ""},
	} {
		if es, en := Words(c.text, true, nil), Words(c.text, false, nil); es != c.es || en != c.en {
			t.Errorf("%q says %q and %q, want %q and %q", c.text, es, en, c.es, c.en)
		}
	}
	for _, code := range []Code{Publishing, UpdatingPull} {
		if es := Words(known.entry(code).Text+": exit status 1", true, nil); es == "" || strings.Contains(es, "exit") {
			t.Errorf("%s says %q", code, es)
		}
	}
}
