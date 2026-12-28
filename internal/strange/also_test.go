package strange

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	webSource  = "https://github.com/acme/web.git"
	commonNote = "---\nname: house-style\ndescription: Releases carry the licence of each font\nkind: decision\nscope: project:common\n" +
		"sources: [file:api/fonts.go]\napplies_to: ['fonts/**']\n---\n\nEach font keeps its licence beside it.\n"
)

// sharing is acme/api, whose project is api and which reads common too, with a shelf the brain does not have, and
// acme/web, which reads only its own.
func sharing(t *testing.T) *Strange {
	t.Helper()
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}, {Source: webSource}}})
	for p, content := range map[string]string{
		"remotes.yaml":                    "acme/api:\n  project: api\n  dir: api\n  also: [common, missing]\nacme/web:\n  project: web\n  dir: web\n",
		"projects/api/deploy.md":          deployNote,
		"projects/web/deploy.md":          strings.ReplaceAll(deployNote, "project:api", "project:web"),
		"projects/common/house-style.md":  commonNote,
		"projects/common/archive/past.md": strings.ReplaceAll(commonNote, "house-style", "past"),
	} {
		if _, err := s.Store.PutBrain(p, []byte(content), "", "pc", "push"); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestATaskGetsTheNotesOfTheShelvesItsRepositoryShares(t *testing.T) {
	s, ctx := sharing(t), context.Background()
	const shared = "projects/common/house-style.md"
	for source, want := range map[string]bool{apiSource: true, webSource: false} {
		task, _ := s.Store.Add(store.Task{Source: source, Text: "Change the fonts"})
		_, own := s.ShelfNotesFor(ctx, task)[shared]
		_, weighed := s.BrainFor(ctx, task)[shared]
		_, decided := s.DecisionsFor(ctx, task)[shared]
		block := slices.Contains(s.NotesFor(ctx, task).Paths, shared)
		if own != want || weighed != want || decided != want || block != want {
			t.Errorf("%s: the shared note in its own copy %v, what it learns against %v, its decisions %v and its block %v; want %v",
				source, own, weighed, decided, block, want)
		}
		if _, ok := s.ShelfNotesFor(ctx, task)["projects/common/archive/past.md"]; ok {
			t.Errorf("%s gets an archived note", source)
		}
	}
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Next"})
	if got := s.ShelvesFor(ctx, task); !slices.Equal(got, []string{"api", "common", "missing"}) {
		t.Errorf("the shelves of acme/api = %v, want its project's first", got)
	}
}

// learnShared has a task on acme/api learn a note, which the reviewer of the notes approves.
func learnShared(t *testing.T, s *Strange, lesson, name string) store.LearnedNote {
	t.Helper()
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Change the fonts"})
	report := `{"Learned":[` + lesson + `],"NoteVerdicts":[{"name":"` + name + `","keep":true,"why":"True."}],"NoteReview":{"Subtype":"success"}}`
	s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	s.Learned(context.Background(), task.ID)
	return learnedOf(t, s, task.ID)[name]
}

func TestWhatATaskLearnsNeverGoesToAShelfItsRepositoryShares(t *testing.T) {
	s := sharing(t)
	if got := learnShared(t, s, retryBudget, "retry-budget"); got.Outcome != store.NoteKept || got.Path != "projects/api/retry-budget.md" {
		t.Errorf("a new note = %+v, want it on the project's shelf", got)
	}
	update := `{"name":"house-style","description":"Fonts of the api carry two licences","kind":"decision","body":"Two files beside each.",` +
		`"sources":["file:api/fonts.go"],"action":"update","target":"projects/common/house-style.md","why":"w"}`
	if got := learnShared(t, s, update, "house-style"); got.Outcome != store.NoteKept || got.Path != "projects/api/house-style.md" {
		t.Errorf("a change to a shared note = %+v, want a note of the project's", got)
	}
	if f, err := s.Store.BrainFile("projects/common/house-style.md"); err != nil || string(f.Content) != commonNote {
		t.Errorf("the shared note changed: %v\n%s", err, f.Content)
	}
}

func TestARepositoryThatOnlySharesLearnsOnAShelfOfItsOwn(t *testing.T) {
	s := sharing(t)
	f, _ := s.Store.BrainFile("remotes.yaml")
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  also: [common]\n"), f.Sha, "pc", "push")
	if got := learnShared(t, s, retryBudget, "retry-budget"); got.Path != "projects/api/retry-budget.md" {
		t.Errorf("without a project, what the task learned = %+v, want it on a shelf named after the repository", got)
	}
}

func TestADecisionOfASharedShelfStaysAsItIs(t *testing.T) {
	s, ctx := sharing(t), context.Background()
	notes := s.DecisionNotes(ctx, "acme/api")
	at := slices.IndexFunc(notes, func(n memory.DecisionNote) bool { return n.Path == "projects/common/house-style.md" })
	if at < 0 {
		t.Fatalf("the questions on acme/api's pull requests do not see the shared decision: %+v", notes)
	}
	d := Decided{Pull: pullOf(3, "Fonts"), Subject: "Fonts go without licence", Kept: "Fonts go without licence", Rejected: "with it", Cites: &notes[at]}
	if id, err := s.ProposeDecision(ctx, d); err != nil || id != "" {
		t.Errorf("a decision that keeps to a shared one proposed %q: %v", id, err)
	}
	d.Against = true
	id, err := s.ProposeDecision(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Store.GetProposal(id); len(p.Items) != 1 || p.Items[0].Shelf != "api" || p.Items[0].Path != "" {
		t.Errorf("a decision against a shared one = %+v, want a new note of the project's", p.Items)
	}
}
