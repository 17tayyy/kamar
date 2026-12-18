package strange

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheDecisionsOfAProjectReachItsTasksWithLearningOff(t *testing.T) {
	s, _ := setup(t)
	no := false
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Learn: &no, ReviewNotes: &no})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	s.Store.PutBrain("projects/api/retry.md", []byte(strings.Replace(deployNote, "kind: decision", "kind: pitfall", 1)), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Retry webhooks"})
	got := s.DecisionsFor(context.Background(), task)
	if len(got) != 1 || got["projects/api/deploy.md"] != deployNote {
		t.Errorf("the decisions of the task = %v", got)
	}
	if notes := s.DecisionNotes(context.Background(), "acme/api"); len(notes) != 1 || notes[0].Name != "deploy" {
		t.Errorf("the decisions of a pull request's repository = %+v", notes)
	}
}

func TestADecisionOfAPullRequestRewritesTheNoteOfItsName(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Strange: config.Strange{Language: "es"}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	p := store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 3, Title: "Deploy", URL: "https://github.com/acme/api/pull/3"}, Files: []github.File{{Path: "deploy.sh"}}}
	id, err := s.ProposeDecision(context.Background(), Decided{Pull: p, Kept: "Deploy on tags", Rejected: "deploy on every push"})
	if err != nil {
		t.Fatal(err)
	}
	pr, _ := s.Store.GetProposal(id)
	if len(pr.Items) != 1 || pr.Items[0].Path != "" || pr.Items[0].Shelf != "api" || !strings.Contains(pr.Why, "acme/api#3") {
		t.Fatalf("the proposal = %+v", pr)
	}
	n, err := note.Parse([]byte(pr.Items[0].Note))
	if err != nil || n.Name != "deploy-on-tags" || n.Scope != "project:api" || strings.Join(n.AppliesTo, ",") != "deploy.sh" || !strings.Contains(n.Body, "Descartado: deploy on every push") {
		t.Errorf("the note = %+v %v", n, err)
	}

	id, err = s.ProposeDecision(context.Background(), Decided{Pull: p, Subject: "The greeting is in uppercase.", Kept: "lowercase, as now", Rejected: "The greeting is in uppercase.", Changed: true})
	pr, _ = s.Store.GetProposal(id)
	if n, err := note.Parse([]byte(pr.Items[0].Note)); err != nil || n.Name != "the-greeting-is-in-uppercase" || n.Description != "lowercase, as now, en vez de: The greeting is in uppercase." {
		t.Errorf("the note of a decision changed = %+v %v", n, err)
	}

	id, err = s.ProposeDecision(context.Background(), Decided{Pull: p, Kept: "deploy", Rejected: "x"})
	if pr, _ := s.Store.GetProposal(id); err != nil || len(pr.Items) != 1 || pr.Items[0].Path != "projects/api/deploy.md" || pr.Items[0].Sha == "" {
		t.Errorf("a decision named as a note the shelf has = %+v %v", pr.Items, err)
	}
}

func TestADecisionThatKeepsToTheBrainsConfirmsItsNote(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	cites := &memory.DecisionNote{Path: "projects/api/deploy.md", Name: "deploy", Description: "Deploys on tags"}
	p := store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 3, Title: "Deploy", URL: "https://github.com/acme/api/pull/3"}}
	id, err := s.ProposeDecision(context.Background(), Decided{Pull: p, Subject: "It deploys on tags.", Kept: "It deploys on tags.", Rejected: "on every push", Cites: cites, Why: "Tags are reviewed."})
	if err != nil {
		t.Fatal(err)
	}
	pr, _ := s.Store.GetProposal(id)
	n, err := note.Parse([]byte(pr.Items[0].Note))
	if len(pr.Items) != 1 || pr.Items[0].Path != "projects/api/deploy.md" || err != nil || n.Description != "Deploys on tags" ||
		!slices.Contains(n.Sources, "https://github.com/acme/api/pull/3") || !strings.Contains(n.Body, "Tags.") || !strings.Contains(n.Body, "Tags are reviewed.") {
		t.Errorf("the confirmed note = %+v %+v %v", pr.Items, n, err)
	}
}

// decide proposes what the user decided of a decision of a pull request, approves it and says what came of it.
func decide(t *testing.T, s *Strange, d Decided) string {
	t.Helper()
	id, err := s.ProposeDecision(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Decide(context.Background(), id, []int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	return p.Items[0].Outcome
}

func pullOf(number int, title string) store.Pull {
	return store.Pull{Repo: "acme/api", Pull: github.Pull{Number: number, Title: title, URL: fmt.Sprintf("https://github.com/acme/api/pull/%d", number)}}
}

func TestDecisionsOnOtherSubjectsAreAllWritten(t *testing.T) {
	for language, ds := range map[string][]Decided{
		"es": {
			{Pull: pullOf(183, "fix(blog): la cola de publicación no pierde entradas ni las saca vacías"),
				Kept:     "Con una hora explícita, la entrada sale a esa hora aunque no sea un hueco de la cola.",
				Rejected: "Mover la entrada al siguiente hueco libre de la cola."},
			{Pull: pullOf(183, "fix(blog): la cola de publicación no pierde entradas ni las saca vacías"),
				Kept:     "Un borrador sin texto se queda en la lista y avisa a quien lo escribió.",
				Rejected: "Borrarlo al pasar una semana."},
			{Pull: pullOf(184, "fix(http): un cliente que cuelga a medias ya no cuenta como un 500"),
				Kept:     "Las peticiones que corta el cliente se apuntan como 499 y no avisan a nadie.",
				Rejected: "Seguir contándolas como errores del servidor."},
			{Pull: pullOf(185, "fix(panel): el resumen ya no enseña las reglas internas"),
				Kept:     "Si una sola acusación no tiene pruebas, se quita esa y se enseña el resto.",
				Rejected: "Descartar el resumen entero."},
		},
		"en": {
			{Pull: pullOf(21, "fix(blog): the queue loses no posts"),
				Kept:     "A post with a set time goes out then, even outside the queue.",
				Rejected: "Move it to the next free slot."},
			{Pull: pullOf(21, "fix(blog): the queue loses no posts"),
				Kept:     "An empty draft stays listed and warns its author.",
				Rejected: "Delete it after a week."},
			{Pull: pullOf(22, "fix(http): a client that hangs up is no 500"),
				Kept:     "Requests cut by the client are logged as 499.",
				Rejected: "Count them as server errors."},
		},
	} {
		s, _ := setup(t)
		s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Strange: config.Strange{Language: language}})
		s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "laptop", "push")
		for _, d := range ds {
			if got := decide(t, s, d); !strings.HasPrefix(got, "wrote the note projects/api/") {
				t.Errorf("%s: the decision %q = %s", language, d.Kept, got)
			}
		}
	}
}

func TestADecisionTheBrainHasIsNotWrittenTwice(t *testing.T) {
	for language, ds := range map[string][2]Decided{
		"es": {
			{Pull: pullOf(184, "fix(http): un cliente que cuelga a medias ya no cuenta como un 500"),
				Kept:     "Las peticiones que corta el cliente se apuntan como 499 y no avisan a nadie.",
				Rejected: "Seguir contándolas como errores del servidor."},
			{Pull: pullOf(201, "feat(registro): estados más claros"),
				Kept:     "Cuando el cliente corta una petición, se apunta como 499 y no avisan a nadie.",
				Rejected: "Contarlas como errores del servidor."},
		},
		"en": {
			{Pull: pullOf(22, "fix(http): a client that hangs up is no 500"),
				Kept:     "Requests cut by the client are logged as 499.",
				Rejected: "Count them as server errors."},
			{Pull: pullOf(40, "feat(log): clearer states"),
				Kept:     "Log as 499 the requests the client cut.",
				Rejected: "Server errors."},
		},
	} {
		s, _ := setup(t)
		s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Strange: config.Strange{Language: language}})
		s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "laptop", "push")
		if got := decide(t, s, ds[0]); !strings.HasPrefix(got, "wrote the note ") {
			t.Fatalf("%s: the first decision = %s", language, got)
		}
		again := ds[0]
		again.Pull, again.Subject = ds[1].Pull, "499"
		for _, d := range []Decided{again, ds[1]} {
			if got := decide(t, s, d); !strings.HasPrefix(got, "not written: This looks like the same subject as projects/api/") {
				t.Errorf("%s: the same decision, as %q = %s", language, d.Kept, got)
			}
		}
	}
}

func TestADecisionRewritesTheNoteWhoseNameBrokeAtItsAccentsAndRenamesIt(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Strange: config.Strange{Language: "es"}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "laptop", "push")
	const broken, whole = "un-solo-id-inv-lido-rechaza-la-petici-n-entera", "un-solo-id-invalido-rechaza-la-peticion-entera"
	what := "Un solo id inválido rechaza la petición entera."
	s.Store.PutBrain("projects/api/"+broken+".md", []byte("---\nname: "+broken+"\ndescription: "+what+"\nkind: decision\nscope: project:api\ntags: [decisions]\n"+
		"sources:\n  - https://github.com/acme/api/pull/12\n---\n\nDecidido al repasar https://github.com/acme/api/pull/12 («fix: ids»).\n\nSe queda: "+what+"\nDescartado: saltarse ese id\n"), "", "laptop", "push")
	s.Store.PutBrain("projects/api/ids.md", []byte("---\nname: ids\ndescription: Cómo son los ids\nkind: reference\nscope: project:api\n---\n\nSegún [["+broken+"]].\n"), "", "laptop", "push")

	got := decide(t, s, Decided{Pull: pullOf(30, "feat(api): ids sueltos"), Subject: what, Kept: "Saltarse ese id y seguir con los demás.", Rejected: what, Changed: true})
	if want := "rewrote the note projects/api/" + broken + ".md as projects/api/" + whole + ".md"; got != want {
		t.Fatalf("the decision = %s, want %s", got, want)
	}
	if _, err := s.Store.BrainFile("projects/api/" + broken + ".md"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the note of the broken name is still there: %v", err)
	}
	f, err := s.Store.BrainFile("projects/api/" + whole + ".md")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := note.Parse(f.Content); err != nil || n.Name != whole || !strings.Contains(n.Body, "Se queda: Saltarse ese id") || !slices.Contains(n.Sources, "https://github.com/acme/api/pull/30") {
		t.Errorf("the note = %s %v", f.Content, err)
	}
	if f, _ := s.Store.BrainFile("projects/api/ids.md"); !strings.Contains(string(f.Content), "[["+whole+"]]") {
		t.Errorf("the note that links to it = %s", f.Content)
	}
}

func TestTheNameOfADecisionsNoteDropsItsAccents(t *testing.T) {
	for text, want := range map[string]string{
		"Si una sola acusación no tiene pruebas, se quita esa.": "si-una-sola-acusacion-no-tiene-pruebas-se-quita-esa",
		"Un id inválido rechaza la petición\nentera":            "un-id-invalido-rechaza-la-peticion",
		"ÑANDÚ, pingüino y Çedilla":                             "nandu-pinguino-y-cedilla",
		"…":                                                     "decision",
	} {
		if got := noteName(text); got != want {
			t.Errorf("noteName(%q) = %s, want %s", text, got, want)
		}
	}
}
