package strange

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

type givenName struct {
	N    int    `json:"n"`
	Name string `json:"name"`
}

func namesOf(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	all, err := st.NoteNames()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for p, n := range all {
		out[p] = n.Name
	}
	return out
}

func TestAShortNameHasAtMostSixWords(t *testing.T) {
	for in, want := range map[string]string{
		" «Pager retries». ":                "Pager retries",
		"One two  three four five six":      "One two three four five six",
		"One two three four five six seven": "",
		".env keys":                         ".env keys",
		"":                                  "",
		strings.Repeat("long", 20):          "",
		"The order of `deploy.sh`":          "The order of deploy.sh",
		"Límite de lecturas\nde la tienda por hora": "",
	} {
		if got := ShortName(in); got != want || len(strings.Fields(got)) > NameWords {
			t.Errorf("ShortName(%q) = %q, not %q", in, got, want)
		}
	}
}

func TestANoteIsNamedOnceAndAgainOnlyWhenItChangesALot(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	const pager, deploy = "projects/acme/pager-retries.md", "projects/acme/deploy-order.md"
	putNote(t, s.Store, pager, pagerNote)
	putNote(t, s.Store, deploy, shownNote)
	before, _ := s.Store.BrainFiles()
	version, _ := s.Store.Version()
	name := func(names ...givenName) int {
		t.Helper()
		say(t, state, "names", map[string]any{"names": names})
		n, err := s.NameNotes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	// What an agent gives a note does not say which is first: both get the same.
	if n := name(givenName{1, "A short name."}, givenName{2, "A short name"}); n != 2 {
		t.Fatalf("it named %d notes, not 2", n)
	}
	if got := namesOf(t, s.Store); got[pager] != "A short name" || got[deploy] != "A short name" {
		t.Fatalf("the names are %v", got)
	}
	if now, _ := s.Store.Version(); now == version {
		t.Fatal("the names do not tell the clients")
	}
	after, _ := s.Store.BrainFiles()
	for i := range before {
		if before[i].Sha != after[i].Sha {
			t.Fatalf("naming %s changed it", before[i].Path)
		}
	}
	if n := name(); n != 0 {
		t.Fatalf("it asked again for %d notes that have a name", n)
	}
	edit := func(p, content string) {
		t.Helper()
		f, err := s.Store.BrainFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Store.PutBrain(p, []byte(content), f.Sha, "PC", "edit"); err != nil {
			t.Fatal(err)
		}
	}
	edit(pager, strings.Replace(pagerNote, "three times; ", "3 times; ", 1))
	if n := name(givenName{1, "Another"}); n != 0 || namesOf(t, s.Store)[pager] != "A short name" {
		t.Fatalf("a small change named %d notes: %v", n, namesOf(t, s.Store))
	}
	edit(pager, "---\nname: pager-retries\ndescription: Nobody uses that beeper since January\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/pager.go\n---\n\nAlerts go to chat.\n")
	if n := name(givenName{1, "Alerts in the chat"}); n != 1 || namesOf(t, s.Store)[pager] != "Alerts in the chat" {
		t.Fatalf("a large change named %d notes: %v", n, namesOf(t, s.Store))
	}
}

func TestANoteThatChangesWhileItIsNamedIsNamedAgain(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	const p = "projects/acme/pager-retries.md"
	putNote(t, s.Store, p, pagerNote)
	say(t, state, "names", map[string]any{"names": []givenName{{1, "The pager retries"}}})
	hold := filepath.Join(state, "hold")
	if err := os.WriteFile(hold, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	named := make(chan error, 1)
	go func() {
		_, err := s.NameNotes(context.Background())
		named <- err
	}()
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(state, "kinds")); err == nil {
			break
		} else if i > 200 {
			t.Fatal("no agent was asked for the name")
		}
		time.Sleep(20 * time.Millisecond)
	}
	f, err := s.Store.BrainFile(p)
	if err != nil {
		t.Fatal(err)
	}
	after := "---\nname: pager-retries\ndescription: Nobody uses that beeper since January\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/pager.go\n---\n\nAlerts go to chat.\n"
	if _, err := s.Store.PutBrain(p, []byte(after), f.Sha, "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	if err := <-named; err != nil {
		t.Fatal(err)
	}
	say(t, state, "names", map[string]any{"names": []givenName{{1, "Alerts in the chat"}}})
	if n, err := s.NameNotes(context.Background()); n != 1 || err != nil {
		t.Fatalf("the note as it is now was asked about %d times: %v", n, err)
	}
	if got := namesOf(t, s.Store)[p]; got != "Alerts in the chat" {
		t.Fatalf("it kept the name of the text before: %q", got)
	}
}

func TestANoteWithNoGoodNameStaysWithoutOne(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	const p = "projects/acme/pager-retries.md"
	putNote(t, s.Store, p, pagerNote)
	say(t, state, "names", map[string]any{"names": []givenName{{1, "The pager retries three times before it gives up"}}})
	for range nameTries {
		if n, err := s.NameNotes(context.Background()); n != 1 || err != nil {
			t.Fatalf("it asked for %d: %v", n, err)
		}
	}
	if n, err := s.NameNotes(context.Background()); n != 0 || err != nil {
		t.Fatalf("it goes on asking: %d, %v", n, err)
	}
	if got := namesOf(t, s.Store)[p]; got != "" {
		t.Fatalf("a name of nine words was kept: %q", got)
	}
}

func TestANoteThatMovesKeepsItsNameAndOneForgottenLeavesNone(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	const p, idle = "projects/acme/pager-retries.md", "projects/acme/old-cron.md"
	putNote(t, s.Store, p, pagerNote)
	putNote(t, s.Store, idle, idleNote)
	say(t, state, "names", map[string]any{"names": []givenName{{1, "One"}, {2, "One"}}})
	if _, err := s.NameNotes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ForgetNote("PC", p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.brain().Archive(idle, true, "PC"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.NameNotes(context.Background()); n != 0 || err != nil {
		t.Fatalf("it asked for %d: %v", n, err)
	}
	if got := namesOf(t, s.Store); len(got) != 1 || got["projects/acme/archive/old-cron.md"] != "One" {
		t.Fatalf("the names are %v", got)
	}
}

func TestTheNamingWaitsForThePlanAndForAnAnswer(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	putNote(t, s.Store, "projects/acme/pager-retries.md", pagerNote)
	s.Held = func() string { return "the week is used up" }
	if n, err := s.NameNotes(context.Background()); n != 0 || err != nil {
		t.Fatalf("with no plan it asked for %d: %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(state, "kinds")); err == nil {
		t.Fatal("an agent ran with no plan")
	}
	s.Held = nil
	if _, err := s.NameNotes(context.Background()); err == nil {
		t.Fatal("an agent that gives no answer is no error")
	}
	if got := namesOf(t, s.Store); len(got) != 0 {
		t.Fatalf("the names are %v", got)
	}
}
