package strange

import (
	"context"
	"encoding/json"
	"maps"
	"os/exec"
	"path/filepath"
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

func TestARepositoryKamarAddsGetsNothingSharedAndLeavesTheAlsoOfTheRest(t *testing.T) {
	s, ctx := sharing(t), context.Background()
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}, {Source: webSource}, {Source: errorsSource}}})
	const own = "projects/errors/deploy.md"
	if _, err := s.Store.PutBrain(own, []byte(strings.ReplaceAll(deployNote, "project:api", "project:errors")), "", "pc", "push"); err != nil {
		t.Fatal(err)
	}
	got := func(when string) {
		t.Helper()
		task, _ := s.Store.Add(store.Task{Source: errorsSource, Text: "Change the fonts"})
		copied := slices.Sorted(maps.Keys(s.ShelfNotesFor(ctx, task)))
		block, decided := s.NotesFor(ctx, task).Paths, slices.Sorted(maps.Keys(s.DecisionsFor(ctx, task)))
		t.Logf("%s, a task of acme/errors starts with %q, has the decisions %q and the copy %q", when, block, decided, copied)
		if !slices.Contains(copied, own) {
			t.Errorf("%s, a task does not get the note of its own project", when)
		}
		for _, p := range slices.Concat(copied, block, decided) {
			if strings.HasPrefix(p, "projects/common/") {
				t.Errorf("%s, a task of a repository with no also gets %s", when, p)
			}
		}
	}
	before, _ := remotesOf(t, s)
	got("out of remotes.yaml")
	learnIn(t, s, errorsSource)
	after, r := remotesOf(t, s)
	t.Logf("remotes.yaml once kamar added it:\n%s", after.Content)
	if !strings.HasPrefix(string(after.Content), string(before.Content)) {
		t.Errorf("the entries there were did not stay as they were:\n%s", after.Content)
	}
	if added := r["acme/errors"]; len(r) != 3 || !added.Equal(memory.Remote{Project: "errors", Dir: "errors"}) || !slices.Equal(r["acme/api"].Shared(), []string{"common", "missing"}) {
		t.Errorf("remotes.yaml = %+v", r)
	}
	got("once kamar added it")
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
	p, _ := s.Store.GetProposal(id)
	if len(p.Items) != 1 || p.Items[0].Shelf != "api" || p.Items[0].Path != "" {
		t.Errorf("a decision against a shared one = %+v, want a new note of the project's", p.Items)
	}
}

func TestADecisionAgainstASharedOneTakesItsPlaceInItsProjectOnly(t *testing.T) {
	const shared, own = "projects/common/house-style.md", "projects/api/fonts-go-without-licence.md"
	for name, c := range map[string]struct{ subject, path string }{
		"another name":               {"Fonts go without licence", own},
		"the name of the shared one": {"House style", "projects/api/house-style-api.md"},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx := sharing(t), context.Background()
			remotes, _ := s.Store.BrainFile("remotes.yaml")
			if _, err := s.Store.PutBrain("remotes.yaml", []byte(string(remotes.Content)+"  also: [common]\n"), remotes.Sha, "pc", "push"); err != nil {
				t.Fatal(err)
			}
			notes := s.DecisionNotes(ctx, "acme/api")
			at := slices.IndexFunc(notes, func(n memory.DecisionNote) bool { return n.Path == shared })
			id, err := s.ProposeDecision(ctx, Decided{Pull: pullOf(3, "Fonts"), Subject: c.subject, Kept: "Fonts go without licence", Rejected: "with it",
				Files: []string{"fonts/a.css"}, Cites: &notes[at], Against: true})
			if err != nil {
				t.Fatal(err)
			}
			if p, err := s.Decide(ctx, id, []int{1}, false); err != nil {
				t.Fatalf("the note was not kept: %v\n%+v", err, p.Items)
			}
			f, err := s.Store.BrainFile(c.path)
			if err != nil || !strings.Contains(string(f.Content), "supersedes: [house-style]") || !strings.Contains(string(f.Content), "[[house-style]]: Releases carry the licence of each font") {
				t.Fatalf("the project's note does not say what it takes the place of: %v\n%s", err, f.Content)
			}
			for source, want := range map[string]bool{apiSource: false, webSource: true} {
				task, _ := s.Store.Add(store.Task{Source: source, Text: "Change the fonts"})
				_, decided := s.DecisionsFor(ctx, task)[shared]
				_, copied := s.ShelfNotesFor(ctx, task)[shared]
				block := slices.Contains(s.NotesFor(ctx, task).Paths, shared)
				asked := slices.ContainsFunc(s.DecisionNotes(ctx, strings.TrimSuffix(strings.TrimPrefix(source, "https://github.com/"), ".git")),
					func(n memory.DecisionNote) bool { return n.Path == shared })
				if decided != want || block != want || asked != want {
					t.Errorf("%s: the shared decision in its decisions %v, its block %v and its pull requests %v; want %v", source, decided, block, asked, want)
				}
				if !copied {
					t.Errorf("%s: the copy of the notes lacks the shared decision, which the project's links to", source)
				}
			}
			// Deciding again on the same subject leaves the shared one out still.
			id, err = s.ProposeDecision(ctx, Decided{Pull: pullOf(4, "Fonts again"), Subject: strings.ReplaceAll(noteStem(c.path), "-", " "), Kept: "No licence at all", Rejected: "with it"})
			if err != nil {
				t.Fatal(err)
			}
			if p, _ := s.Store.GetProposal(id); len(p.Items) != 1 || p.Items[0].Path != c.path || !strings.Contains(p.Items[0].Note, "supersedes: [house-style]") {
				t.Errorf("deciding again on it = %+v", p.Items)
			}
		})
	}
}

func TestTheCheckReadsASharedNoteAgainstWhoReadsItButNotItsPending(t *testing.T) {
	pending := func(shelf, name string) string {
		return "---\nname: " + name + "\ndescription: Turn the flag on once it ships\nkind: pitfall\nscope: project:" + shelf +
			"\npending: release\nsources:\n  - file:api/pager.go\n---\n\nTurn it on.\n"
	}
	for name, c := range map[string]struct{ remotes, want string }{
		"only shared":              {"acme/api:\n  project: acme\n  dir: api\n  also: [common]\n", "acme/own-flag release, acme/old-file api/old.go, common/moved api/old.go"},
		"the repository's project": {"acme/api:\n  project: common\n  dir: api\n", "common/flag release, common/moved api/old.go"},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := keeper(t)
			remotes, _ := s.Store.BrainFile("remotes.yaml")
			if _, err := s.Store.PutBrain("remotes.yaml", []byte(c.remotes), remotes.Sha, "pc", "push"); err != nil {
				t.Fatal(err)
			}
			for p, content := range map[string]string{"projects/common/flag.md": pending("common", "flag"), "projects/acme/own-flag.md": pending("acme", "own-flag"),
				"projects/common/moved.md": strings.NewReplacer("old-file", "moved", "project:acme", "project:common").Replace(oldNote)} {
				if _, err := s.Store.PutBrain(p, []byte(content), "", "pc", "push"); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := exec.Command("git", "-C", filepath.Join(s.Data, "repos", "api"), "tag", "v1.0.0", "origin/HEAD").CombinedOutput(); err != nil {
				t.Fatalf("git tag: %v\n%s", err, out)
			}
			bc, err := s.CheckBrain(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range bc.Findings {
				got = append(got, strings.TrimSuffix(strings.TrimPrefix(f.Note, "projects/"), ".md")+" "+f.Ref)
			}
			want := strings.Split(c.want, ", ")
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("the check found %q, want %q (skipped: %v)", got, want, bc.Skipped)
			}
		})
	}
}
