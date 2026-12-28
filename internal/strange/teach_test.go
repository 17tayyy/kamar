package strange

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

const taught = "Los precios siempre se enseñan con impuestos. También en el carrito."

func teach(t *testing.T, s *Strange, project, said string) string {
	t.Helper()
	p, _, err := s.TeachNote(context.Background(), "phone", project, said)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWhatTheUserTeachesIsANoteAtOnceAndAnAgentPutsItInOrderOnceThePlanLetsIt(t *testing.T) {
	s, state := saidFixture(t)
	full := "the plan is at 95%"
	s.Held = func() string { return full }
	p := teach(t, s, "acme", "  "+taught+"\r\n")
	if p != "projects/api/los-precios-siempre-se-ensenan-con-impuestos.md" {
		t.Errorf("its file = %s", p)
	}
	n := parsed(t, s.Store, p)
	if n.Description != "Los precios siempre se enseñan con impuestos." || strings.TrimSpace(n.Body) != taught || string(n.Kind) != "preference" || len(n.Sources) > 0 {
		t.Errorf("the note = %+v", n)
	}
	if w := wordsOn(t, s, p); !w.Taught() || w.Said != taught || w.State != store.WordsWaiting {
		t.Errorf("what kamar keeps = %+v", w)
	}
	if index := content(t, s, "projects/api/MEMORY.md"); !strings.Contains(index, "los-precios-siempre") {
		t.Errorf("the index of its shelf =\n%s", index)
	}
	if vs, _ := s.Store.BrainVersions(p, 1); !strings.HasPrefix(vs[0].Op, "teach:") {
		t.Errorf("the history calls it %q", vs[0].Op)
	}
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Show the prices in the cart"})
	if got := s.NotesFor(context.Background(), task).Text; !strings.Contains(got, "impuestos") {
		t.Errorf("a new task does not get it:\n%s", got)
	}
	if again := teach(t, s, "acme", taught); again != p {
		t.Errorf("taught again as it is, it is another note: %s", again)
	}
	if took, err := s.RewriteWaiting(context.Background()); took || err != nil || kinds(t, state) != "" {
		t.Errorf("with the plan full an agent ran: %v %v", took, err)
	}

	full = ""
	say(t, state, "order", map[string]any{"verdict": "ordered", "description": "Precios con impuestos", "body": taught, "kind": "decision", "tags": []string{"Prices"}})
	rewriteNow(t, s)
	n = parsed(t, s.Store, p)
	if n.Description != "Precios con impuestos" || string(n.Kind) != "decision" || strings.Join(n.Tags, " ") != "prices" || strings.TrimSpace(n.Body) != taught {
		t.Errorf("in order = %+v", n)
	}
	if w := wordsOn(t, s, p); w.State != store.WordsDone {
		t.Errorf("once in order = %+v", w)
	}
	if prompt, _ := promptOf(t, state, "order"); !strings.Contains(prompt, taught) || !strings.Contains(prompt, `<note path="`+portPath) && !strings.Contains(prompt, "None.") {
		t.Errorf("the agent reads\n%s", prompt)
	}
	verified(t, s)
	if w := wordsOn(t, s, p); w.State != store.WordsDone {
		t.Errorf("found to hold, it waits to be put in order again: %+v", w)
	}
}

func TestWhatTheUserTeachesOfWhatWasKnownGoesIntoThatNoteAsACorrection(t *testing.T) {
	s, state := saidFixture(t)
	p := teach(t, s, "acme", "La api escucha en el puerto 8080, port 80 es de Caddy")
	say(t, state, "order", map[string]any{"verdict": "same", "note": portPath})
	rewriteNow(t, s)
	if _, err := s.Store.BrainFile(p); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the note they taught is still there: %v", err)
	}
	w := wordsOn(t, s, portPath)
	if w.Taught() || w.State != store.WordsWaiting || !strings.Contains(w.Said, "8080") || !strings.Contains(content(t, s, portPath), "> La api escucha en el puerto 8080") {
		t.Errorf("what they said of the one there was = %+v\n%s", w, content(t, s, portPath))
	}
	if w, _ := s.Store.WordsOn(p); w != nil {
		t.Errorf("what they taught still holds where it was: %+v", w)
	}
	rewriteNow(t, s)
	if n := parsed(t, s.Store, portPath); n.Description != "La api escucha en el 8080" {
		t.Errorf("written again = %q", n.Description)
	}

	if _, err := s.brain().UndoCorrection("phone", portPath); err != nil {
		t.Fatal(err)
	}
	if got := content(t, s, portPath); got != portNote {
		t.Errorf("undone =\n%s", got)
	}
	if got := content(t, s, p); !strings.Contains(got, "8080") {
		t.Errorf("what they taught was lost with it:\n%s", got)
	}
	if took, _ := s.RewriteWaiting(context.Background()); took {
		t.Error("it is taken into the same note again")
	}
}

func TestWhatIsTaughtReachesEveryTaskAlsoFromTheNoteItGoesInto(t *testing.T) {
	for name, c := range map[string]struct{ path, was, kind string }{
		"one no task starts with": {proxyPath, proxyNote, "preference"},
		"one every task has":      {portPath, portNote, "pitfall"},
		"one the user prefers":    {"me/work.md", "---\nname: work\ndescription: Caddy at work\nkind: preference\nscope: global\n---\n\nCaddy for every service.\n", "preference"},
	} {
		t.Run(name, func(t *testing.T) {
			s, state := saidFixture(t)
			project := "acme"
			if strings.HasPrefix(c.path, "me/") {
				putNote(t, s.Store, c.path, c.was)
				project = ""
			}
			kind := func() string { return string(parsed(t, s.Store, c.path).Kind) }
			teach(t, s, project, "Caddy no renueva el certificado de port 80")
			say(t, state, "order", map[string]any{"verdict": "same", "note": c.path})
			rewriteNow(t, s)
			if got := kind(); got != c.kind {
				t.Errorf("with the user's words in front it is a %s", got)
			}
			task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Change a colour"})
			if got := s.NotesFor(context.Background(), task).Text; !strings.Contains(got, "no renueva") {
				t.Errorf("a new task does not get it:\n%s", got)
			}
			say(t, state, "rewrite", map[string]any{"verdict": "rewritten", "description": "Caddy y sus certificados", "body": "No los renueva.", "kind": "reference"})
			rewriteNow(t, s)
			if got := kind(); got != c.kind {
				t.Errorf("written again it is a %s", got)
			}
			if _, _, err := s.CorrectNote("phone", c.path, "Sí los renueva."); err != nil {
				t.Fatal(err)
			}
			say(t, state, "rewrite", map[string]any{"verdict": "rewritten", "description": "Caddy y sus certificados", "body": "Los renueva.", "kind": "reference"})
			rewriteNow(t, s)
			if got := kind(); got != c.kind || wordsOn(t, s, c.path).State != store.WordsDone {
				t.Errorf("corrected after, it is a %s", got)
			}
			for range 2 {
				if _, err := s.brain().UndoCorrection("phone", c.path); err != nil {
					t.Fatal(err)
				}
			}
			if got := content(t, s, c.path); got != c.was {
				t.Errorf("undone =\n%s", got)
			}
		})
	}
}

func TestWhatIsTaughtDoesNotGoIntoANoteOfTheUsersOwnThatNoTaskGets(t *testing.T) {
	for name, kind := range map[string]string{
		"about them":                    "kind: person",
		"on how something of theirs is": "kind: reference",
		"only for their sessions":       "kind: preference\naudience: sessions",
	} {
		t.Run(name, func(t *testing.T) {
			s, state := saidFixture(t)
			const theirs = "me/mails.md"
			was := "---\nname: mails\ndescription: Short mails\nscope: global\n" + kind + "\n---\n\nShort mails, since the operation in May.\n"
			putNote(t, s.Store, theirs, was)
			p := teach(t, s, "", "Short mails, with no greeting")
			say(t, state, "order", map[string]any{"verdict": "same", "note": theirs})
			rewriteNow(t, s)
			if prompt, _ := promptOf(t, state, "order"); !strings.Contains(prompt, "None.") || strings.Contains(prompt, "operation") {
				t.Errorf("the agent is offered it:\n%s", prompt)
			}
			if w := wordsOn(t, s, p); w.State != store.WordsWaiting || content(t, s, theirs) != was {
				t.Errorf("what they taught went into it = %+v\n%s", w, content(t, s, theirs))
			}
			task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Write the mail"})
			if got := s.NotesFor(context.Background(), task).Text; !strings.Contains(got, "with no greeting") || strings.Contains(got, "operation") {
				t.Errorf("a new task gets\n%s", got)
			}
		})
	}
}

func TestANoteAboutTheUserReachesNoTaskOnceCorrectedEither(t *testing.T) {
	s, state := saidFixture(t)
	const theirs = "me/rest.md"
	putNote(t, s.Store, theirs, "---\nname: rest\ndescription: The operation is in May\nkind: person\nscope: global\n---\n\nThe operation is in May.\n")
	if _, _, err := s.CorrectNote("phone", theirs, "It is in June."); err != nil {
		t.Fatal(err)
	}
	say(t, state, "rewrite", map[string]any{"verdict": "rewritten", "description": "The operation is in June", "body": "The operation is in June.", "kind": "preference"})
	rewriteNow(t, s)
	if n := parsed(t, s.Store, theirs); string(n.Kind) != "person" || n.Description != "The operation is in June" {
		t.Errorf("written again = %+v", n)
	}
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Write the mail"})
	if got := s.NotesFor(context.Background(), task).Text; strings.Contains(got, "operation") {
		t.Errorf("a new task gets\n%s", got)
	}
}

func TestWhatWaitsOfAnotherCorrectionStaysWithWhatIsTaughtOfTheSame(t *testing.T) {
	s, state := saidFixture(t)
	s.Held = func() string { return "full" }
	correct(t, s, said)
	teach(t, s, "acme", "La api escucha también por IPv6")
	say(t, state, "order", map[string]any{"verdict": "same", "note": portPath})
	s.Held = nil
	all, _ := s.Store.NoteWords()
	if err := s.orderTaught(context.Background(), all[1]); err != nil {
		t.Fatal(err)
	}
	if got := wordsOn(t, s, portPath).Said; !strings.HasPrefix(got, said) || !strings.Contains(got, "IPv6") {
		t.Errorf("what they said = %q", got)
	}
	if got := content(t, s, portPath); strings.Count(got, "Antes decía:\n") != 1 {
		t.Errorf("the note =\n%s", got)
	}
}

func TestWhatAnAgentMayNotMakeOfANoteTheUserTaught(t *testing.T) {
	for name, answer := range map[string]map[string]any{
		"into a note it was not given": {"verdict": "same", "note": "projects/other/x.md"},
		"without a title":              {"verdict": "ordered", "description": " ", "body": taught, "kind": "preference"},
		"with a link to nowhere":       {"verdict": "ordered", "description": "Precios", "body": "Como en [[nowhere]].", "kind": "preference"},
	} {
		t.Run(name, func(t *testing.T) {
			s, state := saidFixture(t)
			p := teach(t, s, "acme", taught)
			was := content(t, s, p)
			say(t, state, "order", answer)
			rewriteNow(t, s)
			if w := wordsOn(t, s, p); w.Tries != 1 || w.State != store.WordsWaiting || content(t, s, p) != was {
				t.Errorf("after it = %+v\n%s", w, content(t, s, p))
			}
		})
	}
	t.Run("a preference of the user's own is for all their projects, and stays one", func(t *testing.T) {
		s, state := saidFixture(t)
		p := teach(t, s, "", taught)
		if !strings.HasPrefix(p, "me/") {
			t.Fatalf("it went to %s", p)
		}
		say(t, state, "order", map[string]any{"verdict": "ordered", "description": "Precios", "body": taught, "kind": "pitfall"})
		rewriteNow(t, s)
		if n := parsed(t, s.Store, p); string(n.Kind) != "preference" || n.Scope != "global" {
			t.Errorf("in order = %+v", n)
		}
	})
}

func TestWhatTheUserTeachesTakesAnotherNameWhenItsOwnIsTaken(t *testing.T) {
	s, _ := saidFixture(t)
	first := teach(t, s, "acme", taught)
	second := teach(t, s, "acme", taught+" Y en el correo.")
	third := teach(t, s, "", taught)
	if second != strings.TrimSuffix(first, ".md")+"-2.md" || third != "me/los-precios-siempre-se-ensenan-con-impuestos-3.md" {
		t.Errorf("they are at %s, %s and %s", first, second, third)
	}
	if p := teach(t, s, "", "¿¡!?"); p != "me/lo-que-dijiste.md" {
		t.Errorf("with no word it is at %s", p)
	}
}

func TestWhatIsTaughtOfAProjectGoesToTheShelfOfTheRepositoryItNames(t *testing.T) {
	s, _ := saidFixture(t)
	cfg := s.Config.Get()
	cfg.Repos = []config.Repo{{Source: "https://github.com/acme/web", Project: "acme"}, {Source: apiSource, Project: "acme"}, {Source: "https://github.com/acme/jobs", Project: "acme"}}
	s.Config = config.Fixed(cfg)
	f, err := s.Store.BrainFile("remotes.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.PutBrain("remotes.yaml", []byte("acme/web:\n  project: front\nacme/api:\n  project: api\nacme/jobs:\n  project: api\n"), f.Sha, "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	for said, want := range map[string]string{
		"Los colores salen de los tokens":           "api",
		"En web los colores salen de los tokens":    "front",
		"En la api, los errores dicen qué hacer":    "api",
		"Las webs de los clientes no se tocan":      "api",
		"Lo de Web manda sobre lo que diga la api.": "front",
	} {
		if shelf, _ := memory.ShelfOf(teach(t, s, "acme", said)); shelf != want {
			t.Errorf("%q went to %s, want %s", said, shelf, want)
		}
	}
	if got := s.shelvesBeside(context.Background(), "front"); !slices.Contains(got, "api") {
		t.Errorf("a note of the same is looked for in %v", got)
	}
	if _, _, err := s.TeachNote(context.Background(), "phone", "nowhere", taught); !errors.Is(err, memory.ErrInvalid) {
		t.Errorf("in a project kamar does not have: %v", err)
	}
}

func TestWhatLooksLikeASecretIsNotTaughtAnywhere(t *testing.T) {
	s, _ := saidFixture(t)
	before, _ := s.Store.BrainCursor()
	secret := "ghp_" + strings.Repeat("aB3dE5fG7h", 4)[:36]
	_, _, err := s.TeachNote(context.Background(), "phone", "acme", "El token es "+secret)
	if !errors.Is(err, memory.ErrSecret) || strings.Contains(err.Error(), secret) {
		t.Errorf("a secret: %v", err)
	}
	if _, _, err := s.TeachNote(context.Background(), "phone", "acme", " \n"); !errors.Is(err, memory.ErrInvalid) {
		t.Errorf("nothing written: %v", err)
	}
	if after, _ := s.Store.BrainCursor(); after != before {
		t.Error("something was written")
	}
}

func TestATaskDoesNotLearnOverWhatTheUserTaughtMeanwhile(t *testing.T) {
	s, _ := saidFixture(t)
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Prices"})
	s.NotesFor(context.Background(), task)
	p := teach(t, s, "acme", taught)
	it := store.Item{Kind: store.ItemNote, Shelf: "api", Note: "---\nname: precios-impuestos\ndescription: Los precios siempre se enseñan con impuestos, también en el carrito\nkind: preference\nscope: project:api\n---\n\nLos precios siempre se enseñan con impuestos. También en el carrito.\n"}
	if got := s.deniedSince(task.ID, it, it); got != p {
		t.Errorf("what it learned goes over %q", got)
	}
}

func TestATaughtNoteIsForgottenCorrectedAndRecoveredAsAnyOther(t *testing.T) {
	s, state := saidFixture(t)
	p := teach(t, s, "acme", taught)
	was := content(t, s, p)
	if _, _, err := s.ForgetNote("phone", p); err != nil {
		t.Fatal(err)
	}
	if w := wordsOn(t, s, p); w.Kind != store.Forgotten {
		t.Errorf("once forgotten = %+v", w)
	}
	if _, _, err := s.brain().Recover("phone", p); err != nil {
		t.Fatal(err)
	}
	if w := wordsOn(t, s, p); !w.Taught() || content(t, s, p) != was {
		t.Errorf("once recovered = %+v", w)
	}
	if _, err := s.brain().UndoCorrection("phone", p); !errors.Is(err, memory.ErrNoNote) {
		t.Errorf("undoing a correction nobody made: %v", err)
	}
	if _, _, err := s.CorrectNote("phone", p, "Sin impuestos en la web de empresas."); err != nil {
		t.Fatal(err)
	}
	say(t, state, "rewrite", map[string]any{"verdict": "rewritten", "description": "Precios", "body": "Con impuestos, menos en la de empresas.", "kind": "reference"})
	rewriteNow(t, s)
	if n := parsed(t, s.Store, p); string(n.Kind) != "preference" {
		t.Errorf("corrected, its kind = %s, which starts no task", n.Kind)
	}
	if _, err := s.brain().UndoCorrection("phone", p); err != nil {
		t.Fatal(err)
	}
	if w := wordsOn(t, s, p); !w.Taught() || content(t, s, p) != was {
		t.Errorf("with its correction undone = %+v", w)
	}
}

func TestUndoingWhatWasTaughtAndWhatAnAgentMadeOfIt(t *testing.T) {
	s, state := saidFixture(t)
	p := teach(t, s, "acme", taught)
	seq := func() int64 {
		vs, err := s.Store.BrainVersions(p, 1)
		if err != nil || len(vs) == 0 {
			t.Fatal(vs, err)
		}
		return vs[0].Seq
	}
	undo := func() {
		t.Helper()
		if _, err := s.Undo(seq(), "phone"); err != nil {
			t.Fatal(err)
		}
	}
	was := content(t, s, p)
	say(t, state, "order", map[string]any{"verdict": "ordered", "description": "Precios con impuestos", "body": taught, "kind": "preference"})
	rewriteNow(t, s)
	undo()
	if w := wordsOn(t, s, p); w.State != store.WordsFailed || w.Why != store.RewritingUndone || content(t, s, p) != was {
		t.Errorf("as they taught it again = %+v", w)
	}
	undo()
	if w := wordsOn(t, s, p); w.State != store.WordsDone {
		t.Errorf("in order again = %+v", w)
	}

	other := teach(t, s, "", "Los correos, cortos")
	p = other
	undo()
	if w, _ := s.Store.WordsOn(other); w != nil {
		t.Errorf("what they took back still holds: %+v", w)
	}
	undo()
	if w := wordsOn(t, s, other); w.State != store.WordsWaiting || !w.Taught() {
		t.Errorf("brought back = %+v", w)
	}
}
