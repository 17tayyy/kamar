package factory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// asksIn are the words of a decision that are kamar's: its question, its context and its options.
func asksIn(d Decision) string {
	all := []string{d.Question, d.Context}
	for _, o := range d.Options {
		all = append(all, o.Label, o.Effect)
	}
	return strings.Join(all, "\n")
}

// Each question kamar asks on its own is in the language it writes in, with its context and what each option does; what
// an option does and what its agent hears are the same in both.
func TestKamarAsksInTheLanguageItWritesIn(t *testing.T) {
	proofs := []Proof{{Point: "it greets"}, {Point: "it says bye", Files: []string{"bye.txt"}}}
	work := []WorkPoint{{Point: "greet"}, {Point: "say bye", Where: []string{"bye.go:3"}}}
	lacks := func(es bool) []string {
		return slices.Concat(unproven(proofs, Round{}, "/e", es), undone(work, false, map[string][]repo.Lines{}, es))
	}
	for name, tc := range map[string]struct {
		ask    func(es bool) *Decision
		en, es []string
	}{
		"reviewer": {func(es bool) *Decision { return ReviewerStop(2, "- fix it", es) },
			[]string{"The reviewer still finds problems after 2 rounds. How does the work go on?", "its findings are in the last round", "Another round with what the reviewer asks", "Open the PR as it is"},
			[]string{"El revisor sigue viendo problemas tras 2 rondas. ¿Cómo sigue el trabajo?", "lo que encontró está en la última ronda", "Otra ronda con lo que pide el revisor", "Abrir el PR como está", "Lo miro yo", "Cancelar el trabajo"}},
		"reviewer, one round": {func(es bool) *Decision { return ReviewerStop(1, "", es) }, []string{"after 1 round."}, []string{"tras 1 ronda."}},
		"unchanged": {func(es bool) *Decision { return UnchangedStop("Nothing  to\nfix.", "- fix it", es) },
			[]string{"The agent changed nothing for what the reviewer found.", "Its agent said: Nothing to fix.", "Another round all the same"},
			[]string{"El agente no cambió nada de lo que encontró el revisor.", "Su agente dijo: Nothing to fix.", "Otra ronda de todos modos"}},
		"unchanged, saying nothing": {func(es bool) *Decision { return UnchangedStop("", "", es) },
			[]string{"The reviewer's findings are in the last round it read."}, []string{"Lo que encontró el revisor está en la última ronda que leyó."}},
		"again": {func(es bool) *Decision { return RepeatStop("a.go:1 it breaks", "- fix it", true, es) },
			[]string{"The reviewer finds a problem again", "Found again: a.go:1 it breaks"}, []string{"El revisor vuelve a ver un problema", "Lo vuelve a ver: a.go:1 it breaks", "con lo que encontró el revisor dentro."}},
		"maps": {func(es bool) *Decision { return MapsUnchangedStop(lacks(es), "- say it", true, es) },
			[]string{"The agent had a round for what its maps lack", `Missing: point 1, "it greets": the map cites no file for it`, "(and 4 more)", "without what its maps lack"},
			[]string{"El agente tuvo una ronda para completar sus mapas", `Falta: punto 1, "it greets": el mapa no cita ningún archivo`, "(y 4 más)", "sin lo que les falta a sus mapas"}},
		"gates unchanged": {func(es bool) *Decision { return GatesUnchangedStop([]string{"lint", "test"}, "- lint", es) },
			[]string{"The gates still fail, and the agent changed nothing", "Failing: lint, test."}, []string{"Las comprobaciones siguen fallando y el agente no cambió nada", "Fallan: lint, test."}},
		"gates": {func(es bool) *Decision { return GatesStop(3, []string{"lint"}, "- lint", es) },
			[]string{"The gates still fail after 3 rounds.", "Failing: lint. The agent has not seen", "Another round to fix lint"},
			[]string{"Las comprobaciones siguen fallando tras 3 rondas.", "Fallan: lint. El agente todavía no ha visto", "Otra ronda para arreglar lint"}},
		"gates without a name": {func(es bool) *Decision { return GatesStop(3, nil, "", es) }, []string{"Another round to fix the gates"}, []string{"Otra ronda para arreglar las comprobaciones"}},
	} {
		en, es := tc.ask(false), tc.ask(true)
		for _, one := range []struct {
			d     *Decision
			wants []string
		}{{en, tc.en}, {es, tc.es}} {
			if err := one.d.Valid(); err != nil {
				t.Errorf("%s: %v in %+v", name, err, *one.d)
			}
			for _, want := range one.wants {
				if !strings.Contains(asksIn(*one.d), want) {
					t.Errorf("%s does not say %q:\n%s", name, want, asksIn(*one.d))
				}
			}
		}
		if len(en.Options) != len(es.Options) || en.Recommended != es.Recommended {
			t.Fatalf("%s: other options in Spanish: %+v", name, es.Options)
		}
		for i := range en.Options {
			a, b := en.Options[i], es.Options[i]
			if a.Do != b.Do || a.Say != b.Say || a.Label == b.Label || a.Effect == b.Effect {
				t.Errorf("%s: option %d is %+v in English and %+v in Spanish", name, i+1, a, b)
			}
		}
		if said := asksIn(*es); strings.Contains(said, "gates") || strings.Contains(said, "the ") {
			t.Errorf("%s says in Spanish:\n%s", name, said)
		}
	}
}

// What a map lacks is said in both languages, whatever it lacks.
func TestWhatTheMapsLackIsSaidInSpanish(t *testing.T) {
	proofs := []Proof{{Point: "a"}, {Point: "b", Files: []string{"no.txt"}}, {Point: "c", Files: []string{"empty.txt"}}}
	got := strings.Join(slices.Concat(unproven(proofs, Round{Evidence: []EvidenceFile{{Name: "empty.txt"}}}, "/e", true),
		undone([]WorkPoint{{Point: "d"}, {Point: "e", Where: []string{"x.go:1"}}}, false, nil, true)), "\n")
	want := `punto 1, "a": el mapa no cita ningún archivo que lo enseñe, ni dice por qué no se pudo enseñar
punto 2, "b": no.txt no está entre las pruebas de esta ronda
punto 3, "c": empty.txt está vacío
qué hacer, punto 1, "d": el mapa no dice dónde lo hace el cambio, como archivo:línea, ni por qué no se hizo
qué hacer, punto 2, "e": x.go:1 no es una línea que el diff de la rama añada o cambie, así que el punto cuenta como no hecho
lo que quita el cambio: la respuesta no trae la lista REMOVED, con cada cosa que existía y quita, y por qué, o «- nothing»`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Every question kamar asks is a good one in both languages with the longest texts it may have.
func TestKamarsLongestQuestionsAreValid(t *testing.T) {
	long := strings.Repeat("ñandú larguísimo ", 60)
	names := slices.Repeat([]string{"una-comprobación-de-nombre-largo"}, 40)
	what, _ := firstBlocker([]Finding{{Severity: "blocker", File: strings.Repeat("carpeta/", 60) + "a.go", Line: 99999, Problem: long}})
	for _, es := range []bool{false, true} {
		lacks := slices.Concat(unproven([]Proof{{Point: long}, {Point: long}}, Round{}, "/e", es), undone([]WorkPoint{{Point: long, Where: []string{long + ":1"}}}, false, nil, es))
		for name, d := range map[string]*Decision{
			"reviewer":              ReviewerStop(9999, long, es),
			"unchanged":             UnchangedStop(long+"\n\n\n"+long, long, es),
			"again":                 RepeatStop(what, long, true, es),
			"maps":                  MapsUnchangedStop(lacks, long, true, es),
			"gates unchanged":       GatesUnchangedStop(names, long, es),
			"gates":                 GatesStop(9999, names, long, es),
			"gates, one long label": GatesStop(9999, names[:1], long, es),
		} {
			if err := d.Valid(); err != nil {
				t.Errorf("%s, in Spanish %v: %v\n%s", name, es, err, asksIn(*d))
			}
		}
		if c := GatesStop(2, names, "", es).Context; !strings.HasSuffix(c, pick(es, "has not seen their last output yet.", "no ha visto su última salida.")) {
			t.Errorf("the names of the gates leave no room for the rest: %s", c)
		}
	}
}

// The language is the one kamar has, as each run reads it, which another computer gets with the task.
func TestAStopAsksInTheLanguageOfTheFactory(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "verdict-2", "major")
	f := fk.factory(t, true)
	f.Language = func() string { return "español" }
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
	if err != nil || !r.NeedsHuman || r.Decision == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if !strings.HasPrefix(r.Decision.Question, "El revisor sigue viendo problemas tras 2 rondas.") || !strings.HasPrefix(r.Why, "the reviewer still finds problems after 2 rounds") {
		t.Errorf("it stops with %q, for %q", r.Decision.Question, r.Why)
	}
}

// The questions of a task its computer cut are in the language kamar writes in, each with its context, and good with
// the longest texts they may have.
func TestACutTaskAsksInTheLanguageKamarWritesIn(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("palabras y más palabras\n\n", 60)
	session := `"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]`
	for _, tc := range []struct {
		name, report, told, machine string
		en, es                      []string
	}{
		{"cut twice in a round", `{"Worktree":{"Dir":"/w/x"},` + session + `}`, "", "laptop",
			[]string{"stopped again in the round kamar had go on by itself", "is still on laptop.", "Go on where it was", "once that computer answers again"},
			[]string{"se volvió a parar en la ronda con la que kamar ya había seguido solo", "laptop no responde desde 20", "lo que hizo su agente sigue en laptop.", "Seguir donde estaba", "cuando ese ordenador vuelva a responder", "Lo miro yo", "Cancelar el trabajo"}},
		{"cut before its agent started", `{"Worktree":{"Dir":"/w/y"},"Plan":{"verdict":"ready","text":"Do it"}}`, "", "laptop",
			[]string{"stopped before its agent started", "What now?"}, []string{"se paró antes de que empezara su agente", "laptop no responde desde 20"}},
		{"with its worktree gone", `{"Worktree":{"Dir":"/w/z"},` + session + `,"Lost":"` + store.LostWorktree("/w/z") + `"}`, "", "laptop",
			[]string{"what its agent did there is gone", "its worktree, /w/z, is gone from the computer that ran it, so going on"},
			[]string{"lo que hizo allí su agente ya no está", "su worktree, /w/z, ya no está en el ordenador que lo ejecutaba, así que para seguir hace falta un trabajo nuevo."}},
		{"with no worktree", `{` + session + `,"Lost":"` + store.LostNoWorktree + `"}`, "", "laptop",
			[]string{store.LostNoWorktree}, []string{"no tiene worktree en el ordenador que lo ejecutaba"}},
		{"with what it never heard", `{"Worktree":{"Dir":"/w/v"},"Plan":{"verdict":"ready","text":"Do it"}}`, "Use tabs.\n\nAnd\nno spaces.", "laptop",
			[]string{"It had not heard what it was told last: Use tabs. And no spaces."}, []string{"No había oído lo último que se le dijo: Use tabs. And no spaces."}},
		{"with everything long", `{"Worktree":{"Dir":"/w/v"},` + session + `,"Lost":"` + store.LostWorktree("/w/"+strings.Repeat("d", 500)) + `"}`, long, strings.Repeat("m", 300), nil, nil},
		{"going on, with everything long", `{"Worktree":{"Dir":"/w/v"},` + session + `}`, long, strings.Repeat("m", 300), nil, nil},
	} {
		for _, es := range []bool{false, true} {
			s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			s.Writes = func() store.Writing { return store.Writing{Spanish: es} }
			task, _ := s.Add(store.Task{Source: "/code/api", Text: "Cut", Machine: tc.machine})
			claim := func() {
				t.Helper()
				if _, ok, err := s.ClaimFor(tc.machine, "dev"); err != nil || !ok {
					t.Fatalf("%s: nothing to claim: %v", tc.name, err)
				}
			}
			if tc.told != "" {
				claim()
				if err := s.Finish(task.ID, store.Waiting, json.RawMessage(`{"Worktree":{"Dir":"/w/v"},"Question":"Which?"}`), ""); err != nil {
					t.Fatal(err)
				}
				if err := s.Answer(task.ID, tc.told); err != nil {
					t.Fatal(err)
				}
			}
			var got store.Task
			for range 3 {
				claim()
				if err := s.Progress(task.ID, json.RawMessage(tc.report)); err != nil {
					t.Fatal(err)
				}
				if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
					t.Fatalf("Lapse = %d, %v", n, err)
				}
				if got, _ = s.Get(task.ID); got.State == store.NeedsHuman {
					break
				}
			}
			var r Report
			if err := json.Unmarshal(got.Report, &r); err != nil || r.Decision == nil {
				t.Fatalf("%s: it waits with %s, %v", tc.name, got.Report, err)
			}
			if err := r.Decision.Valid(); err != nil {
				t.Errorf("%s, in Spanish %v: %v\n%s", tc.name, es, err, asksIn(*r.Decision))
			}
			wants := tc.en
			if es {
				wants = tc.es
			}
			for _, want := range wants {
				if !strings.Contains(asksIn(*r.Decision), want) {
					t.Errorf("%s, in Spanish %v, does not say %q:\n%s", tc.name, es, want, asksIn(*r.Decision))
				}
			}
			if !reason.Is(r.Why, reason.ComputerGoneSince) || !strings.HasPrefix(r.Why, "the computer running it") {
				t.Errorf("%s: the reason kept is %q", tc.name, r.Why)
			}
			if o := r.Decision.Options[0]; o.Do == DoGoOn && !strings.HasPrefix(o.Say, store.CutGoOn) {
				t.Errorf("%s: its agent hears %q", tc.name, o.Say)
			}
		}
	}
}
