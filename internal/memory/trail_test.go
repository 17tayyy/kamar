package memory

import (
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestANoteAComputerMovedIsKnownByTheNameItCarriedAndByItsSubject(t *testing.T) {
	const from = "projects/acme/webhook-retries.md"
	const was = "---\nname: Webhook retries\ndescription: Webhooks are sent again three times before they are given up\nkind: pitfall\nscope: project:acme\n---\n\nEach try waits twice as long as the one before.\n"
	named := func(name string) string { return strings.Replace(was, "name: Webhook retries", "name: "+name, 1) }
	again := strings.Replace(named("failed-webhooks"), "waits twice as long as the one before", "waits longer than the one before it", 1)
	other := "---\nname: tea\ndescription: They drink it without milk\nkind: pitfall\nscope: project:acme\n---\n\nGreen, in the mornings.\n"
	for name, c := range map[string]struct {
		to, text string
		was      []string
		same     bool
		like     bool
	}{
		"moved to another shelf":                        {"projects/web/webhook-retries.md", other, nil, true, true},
		"its file renamed":                              {"projects/acme/failed-webhooks.md", was, nil, true, true},
		"its file renamed, and changed":                 {"projects/acme/hooks.md", strings.Replace(was, "Each try", "Every one", 1), []string{was}, true, true},
		"its file and its name":                         {"projects/acme/failed-webhooks.md", named("failed-webhooks"), []string{was}, true, true},
		"its file and its name, written with marks":     {"projects/acme/failed-webhooks.md", strings.Replace(named("failed-webhooks"), "scope: project:acme", `scope: "project:acme"`, 1), []string{was}, true, true},
		"its file, its name and its text":               {"projects/acme/failed-webhooks.md", again, []string{was}, false, true},
		"all of it and its shelf":                       {"projects/web/failed-webhooks.md", again, []string{was}, false, true},
		"all of it, and saying it supersedes the first": {"projects/acme/failed-webhooks.md", strings.Replace(again, "kind:", "supersedes: [webhook-retries]\nkind:", 1), []string{was}, false, true},
		"another note":                                  {"projects/acme/tea.md", other, []string{was}, false, false},
		"no note":                                       {"projects/acme/tea.md", "tea", []string{was}, false, false},
	} {
		var versions [][]byte
		for _, v := range c.was {
			versions = append(versions, []byte(v))
		}
		got := Alike(c.to, []byte(c.text), from, store.Sha([]byte(was)), versions...)
		if (got == 1) != c.same || (got > 0) != c.like {
			t.Errorf("%s: %v", name, got)
		}
	}
}
