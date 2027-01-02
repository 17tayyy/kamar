package strange

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

const errorsSource = "https://github.com/acme/errors.git"

const projectLesson = `{"Learned":[{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"No loops.","sources":["file:api/retry.go"]}]}`

func learnIn(t *testing.T, s *Strange, source string) store.Proposal {
	t.Helper()
	ctx := context.Background()
	task, _ := s.Store.Add(store.Task{Source: source, Text: "Retry webhooks"})
	s.Store.Finish(task.ID, store.Done, json.RawMessage(projectLesson), "")
	s.Learned(ctx, task.ID)
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 {
		t.Fatalf("what the task learned was not proposed: %+v", ps)
	}
	return ps[0]
}

func remotesOf(t *testing.T, s *Strange) (store.BrainFile, map[string]memory.Remote) {
	t.Helper()
	f, err := s.Store.BrainFile("remotes.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]memory.Remote
	if err := yaml.Unmarshal(f.Content, &r); err != nil {
		t.Fatalf("remotes.yaml does not parse: %v\n%s", err, f.Content)
	}
	return f, r
}

func TestARepositoryWithoutProjectIsTiedToTheShelfOfWhatItLearned(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: errorsSource, Project: "acme"}}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n  dir: api\n"), "", "pc", "push")

	p := learnIn(t, s, errorsSource)
	if p.Items[0].Shelf != "acme" {
		t.Fatalf("the note goes to the shelf %q, want acme", p.Items[0].Shelf)
	}
	f, r := remotesOf(t, s)
	t.Logf("remotes.yaml after the task:\n%s", f.Content)
	if got := r["acme/errors"]; !got.Equal(memory.Remote{Project: "acme", Dir: "errors"}) {
		t.Errorf("acme/errors in remotes.yaml = %+v, want project acme and dir errors", got)
	}
	if _, err := s.Decide(ctx, p.ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	next, _ := s.Store.Add(store.Task{Source: errorsSource, Text: "Next"})
	if notes := s.NotesFor(ctx, next).Text; !strings.Contains(notes, "Retries share one budget") {
		t.Errorf("the next task of acme/errors does not read the shelf acme: %q", notes)
	}
}

func TestARepositoryWithProjectLeavesRemotesAsTheyAre(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{
		{Source: "https://github.com/acme/api.git", Project: "acme"}, {Source: errorsSource, Project: "acme"}}})
	s.Store.PutBrain("remotes.yaml", []byte("ACME/Api:\n  project: api\n  dir: api\n"), "", "pc", "push")
	before, _ := remotesOf(t, s)

	if p := learnIn(t, s, "https://github.com/acme/api.git"); p.Items[0].Shelf != "api" {
		t.Fatalf("the note goes to the shelf %q, want api", p.Items[0].Shelf)
	}
	if after, _ := remotesOf(t, s); after.Sha != before.Sha {
		t.Errorf("a repository with a project changed remotes.yaml:\n%s", after.Content)
	}

	learnIn(t, s, errorsSource)
	learnIn(t, s, errorsSource)
	f, r := remotesOf(t, s)
	if len(r) != 2 || r["acme/errors"].Project != "acme" || strings.Count(string(f.Content), "acme/errors") != 1 {
		t.Errorf("once tied, acme/errors does not change remotes.yaml again:\n%s", f.Content)
	}
}

func TestTyingARepositoryKeepsTheEntriesThatWere(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: errorsSource, Project: "acme"}}})
	old := "# repos of the user\nzeta/web:\n    project: web\n    dir: web-site\nacme/api: {project: api, dir: api}\n"
	s.Store.PutBrain("remotes.yaml", []byte(old), "", "pc", "push")

	learnIn(t, s, errorsSource)
	f, r := remotesOf(t, s)
	t.Logf("remotes.yaml after the task:\n%s", f.Content)
	if !strings.HasPrefix(string(f.Content), old) {
		t.Errorf("the entries there were did not stay as they were:\n%s", f.Content)
	}
	want := map[string]memory.Remote{"zeta/web": {Project: "web", Dir: "web-site"}, "acme/api": {Project: "api", Dir: "api"},
		"acme/errors": {Project: "acme", Dir: "errors"}}
	if len(r) != len(want) {
		t.Errorf("remotes.yaml = %+v, want %+v", r, want)
	}
	for name, rm := range want {
		if !r[name].Equal(rm) {
			t.Errorf("%s = %+v, want %+v", name, r[name], rm)
		}
	}
}
