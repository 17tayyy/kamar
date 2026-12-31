package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/store"
)

// reposWorld is a kamar whose config lives in a file, with acme/api, whose automerge and setup are set, as its one
// repository.
func reposWorld(t *testing.T) *Server {
	t.Helper()
	s, _ := world(t)
	live, err := config.Open(filepath.Join(t.TempDir(), "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := live.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: src, Base: "main", Setup: "make deps", Gates: []string{"test= go test ./...", "web[web/**]= cd web && pnpm check"},
			AutoMerge: "safe", AutoMergeLines: 40, Verify: "run it"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Config = live
	return s
}

func checkout(t *testing.T) string {
	t.Helper()
	// One in the home, as where a task of kamar's has its temporary folder, is of the project its path there says.
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return dir
}

func TestAddRepoAddsACheckoutAndListReposShowsIt(t *testing.T) {
	s := reposWorld(t)
	var detected []string
	s.Detect = func(rp config.Repo) { detected = append(detected, rp.Source) }
	dir := checkout(t)

	var added struct {
		Added     repoSettings
		Proposing bool
	}
	callOK(t, s, "add_repo", `{"repo":"`+dir+`"}`, &added)
	if added.Added.Source != dir || added.Added.Project != filepath.Base(dir) || !added.Proposing || !slices.Equal(detected, []string{dir}) {
		t.Errorf("add_repo = %+v, proposed for %v", added, detected)
	}
	if text, failed := call(t, s, "add_repo", `{"repo":"`+dir+`"}`); !failed || !strings.Contains(text, "already") {
		t.Errorf("adding it again: %q", text)
	}

	var all struct{ Repos []repoSettings }
	callOK(t, s, "list_repos", `{}`, &all)
	if len(all.Repos) != 2 || all.Repos[1].Source != dir {
		t.Fatalf("list_repos = %+v", all.Repos)
	}
	api := all.Repos[0]
	if api.Repo != "acme/api" || api.Base != "main" || api.Setup != "make deps" || len(api.Gates) != 2 ||
		api.Gates[1].Name != "web" || api.Gates[1].Command != "cd web && pnpm check" || !slices.Equal(api.Gates[1].Paths, []string{"web/**"}) ||
		api.Gates[1].Spec != "web[web/**]= cd web && pnpm check" || api.Proposal != nil {
		t.Errorf("acme/api = %+v", api)
	}
	if s.Writes("list_repos") || !s.Writes("add_repo") || !s.Writes("edit_repo") {
		t.Error("list_repos counts as a change, or add_repo or edit_repo does not")
	}
	for _, name := range []string{"add_repo", "edit_repo"} {
		i := slices.IndexFunc(tools, func(t tool) bool { return t.Name == name })
		if d := tools[i].Description; !strings.Contains(d, "show the user") || !strings.Contains(d, "once they agree") {
			t.Errorf("%s does not say to show the user the change first: %s", name, d)
		}
	}
}

func TestAddRepoTakesAGitHubRepositoryKamarReaches(t *testing.T) {
	s := reposWorld(t)
	var asked []string
	s.Reach = func(_ context.Context, r github.Repo) (string, error) {
		asked = append(asked, r.String())
		if r.Owner == "secret" {
			return "", errors.New("kamar's GitHub access does not let it work on secret/plans")
		}
		return "me", nil
	}
	if text, failed := call(t, s, "add_repo", `{"repo":"secret/plans"}`); !failed || !strings.Contains(text, "does not let it work on secret/plans") {
		t.Errorf("a repository kamar does not reach: %q", text)
	}
	var added struct{ Added repoSettings }
	callOK(t, s, "add_repo", `{"repo":"acme-org/crm"}`, &added)
	if added.Added.Source != "https://github.com/acme-org/crm.git" || added.Added.Project != "acme-org" {
		t.Errorf("add_repo acme-org/crm = %+v", added.Added)
	}
	if !slices.Equal(asked, []string{"secret/plans", "acme-org/crm"}) {
		t.Errorf("kamar checked its access to %v", asked)
	}
	if n := len(s.Config.Get().Repos); n != 2 {
		t.Errorf("kamar has %d repositories, not 2", n)
	}
}

func TestAddRepoRefusesWhatIsNotARepository(t *testing.T) {
	s := reposWorld(t)
	for in, want := range map[string]string{
		t.TempDir():                   "is not a git checkout",
		"https://gitlab.com/acme/api": "is not a GitHub repository",
		"git@bitbucket.org:acme/api":  "is not a GitHub repository",
		"code/api/here":               "full path",
		"":                            "say which repository",
	} {
		if text, failed := call(t, s, "add_repo", `{"repo":"`+in+`"}`); !failed || !strings.Contains(text, want) {
			t.Errorf("add_repo %q = %q, not %q", in, text, want)
		}
	}
	if n := len(s.Config.Get().Repos); n != 1 {
		t.Errorf("kamar has %d repositories, not 1", n)
	}
}

func TestEditRepoChangesOnlyWhatItGets(t *testing.T) {
	s := reposWorld(t)
	var got struct{ Before, After repoSettings }
	callOK(t, s, "edit_repo", `{"repo":"acme/api","gates":["test= go test -race ./...", " ", "lint= go vet ./..."]}`, &got)
	if len(got.Before.Gates) != 2 || got.Before.Gates[0].Command != "go test ./..." ||
		len(got.After.Gates) != 2 || got.After.Gates[0].Command != "go test -race ./..." || got.After.Gates[1].Name != "lint" {
		t.Errorf("edit_repo gates = %+v", got)
	}
	rp := s.Config.Get().Repos[0]
	if rp.Setup != "make deps" || rp.Base != "main" || rp.AutoMerge != "safe" || rp.AutoMergeLines != 40 || rp.Verify != "run it" || rp.Project != "" {
		t.Errorf("changing its gates changed the rest: %+v", rp)
	}
	callOK(t, s, "edit_repo", `{"repo":"api","base":"","project":"Acme"}`, &got)
	rp = s.Config.Get().Repos[0]
	if rp.Base != "" || rp.Project != "Acme" || rp.Setup != "make deps" || len(rp.Gates) != 2 || rp.AutoMerge != "safe" {
		t.Errorf("after changing its base and project: %+v", rp)
	}

	if text, failed := call(t, s, "edit_repo", `{"repo":"acme/api"}`); !failed || !strings.Contains(text, "say what to change") {
		t.Errorf("edit_repo with nothing to change: %q", text)
	}
	if text, failed := call(t, s, "edit_repo", `{"repo":"acme/web","setup":"make"}`); !failed || !strings.Contains(text, "not one of kamar's repositories") {
		t.Errorf("edit_repo on a repository kamar does not have: %q", text)
	}
	if text, failed := call(t, s, "edit_repo", `{"repo":"acme/api","automerge":"off"}`); !failed {
		t.Errorf("edit_repo changed the automerge: %q", text)
	}
	if text, failed := call(t, s, "edit_repo", `{"repo":"acme/api","proposal":"accept"}`); !failed || !strings.Contains(text, "no proposal") {
		t.Errorf("accepting a proposal there is not: %q", text)
	}
}

func TestEditRepoMarksARepositoryPublic(t *testing.T) {
	s := reposWorld(t)
	var got struct{ Before, After repoSettings }
	callOK(t, s, "edit_repo", `{"repo":"acme/api","public":true}`, &got)
	if got.Before.Public || !got.After.Public || !s.Config.Get().Repos[0].Public {
		t.Errorf("marking it public: %+v, kamar.yaml says %v", got, s.Config.Get().Repos[0].Public)
	}
	rp := s.Config.Get().Repos[0]
	if rp.Setup != "make deps" || rp.Base != "main" || len(rp.Gates) != 2 {
		t.Errorf("marking it public changed the rest: %+v", rp)
	}
	callOK(t, s, "edit_repo", `{"repo":"acme/api","setup":"make"}`, &got)
	if !s.Config.Get().Repos[0].Public {
		t.Error("changing its setup unmarked it")
	}
	callOK(t, s, "edit_repo", `{"repo":"acme/api","public":false}`, &got)
	if !got.Before.Public || got.After.Public || s.Config.Get().Repos[0].Public {
		t.Errorf("unmarking it: %+v", got)
	}
}

func TestEditRepoAcceptsTheProposalKamarDetected(t *testing.T) {
	s := reposWorld(t)
	if err := repos.SetSuggestion(s.Store, src, repos.Suggestion{State: "ready", Setup: "uv sync", Verify: "open it",
		Gates: []factory.SetupGate{{Name: "py", Command: "uv run pytest -q", Why: "the CI runs it"}}, Notes: "From ci.yml."}); err != nil {
		t.Fatal(err)
	}
	var all struct{ Repos []repoSettings }
	callOK(t, s, "list_repos", `{"repo":"acme/api"}`, &all)
	if p := all.Repos[0].Proposal; p == nil || p.State != "ready" || p.Setup != "uv sync" || len(p.Gates) != 1 || p.Gates[0].Why != "the CI runs it" {
		t.Fatalf("the proposal list_repos shows = %+v", all.Repos[0].Proposal)
	}
	var got struct{ Before, After repoSettings }
	callOK(t, s, "edit_repo", `{"repo":"acme/api","proposal":"accept","base":"develop"}`, &got)
	rp := s.Config.Get().Repos[0]
	if rp.Setup != "uv sync" || !slices.Equal(rp.Gates, []string{"py= uv run pytest -q"}) || rp.Verify != "open it" || rp.Base != "develop" || rp.AutoMerge != "safe" {
		t.Errorf("after accepting the proposal: %+v", rp)
	}
	if got.After.Proposal != nil || got.Before.Proposal == nil {
		t.Errorf("the proposal before and after = %+v, %+v", got.Before.Proposal, got.After.Proposal)
	}
	if sg, _ := repos.SuggestionOf(s.Store, src); sg.State != "applied" {
		t.Errorf("the proposal is %s", sg.State)
	}
}

func TestAddRepoKeepsTheProjectSettingsWouldGiveIt(t *testing.T) {
	s := reposWorld(t)
	s.Project = "api"
	dir := checkout(t)
	var added struct {
		Added     repoSettings
		Proposing bool
		Note      string
	}
	callOK(t, s, "add_repo", `{"repo":"`+dir+`"}`, &added)
	if added.Added.Project != filepath.Base(dir) {
		t.Errorf("a session of the project api put it in %q, not in its own", added.Added.Project)
	}
	if added.Proposing || !strings.Contains(added.Note, "kamar serve proposes them") {
		t.Errorf("without an agent to propose, add_repo says %+v", added)
	}
}

func TestGetTaskShowsTheGatesItsNextRoundPassesAndThoseEachRoundRan(t *testing.T) {
	s := reposWorld(t)
	src := s.Config.Get().Repos[0].Source
	report := json.RawMessage(`{"Rounds":[{"Number":1,"Gates":[{"Gate":{"Name":"old","Command":"true"},"OK":true}]}]}`)
	for _, c := range []struct {
		own  bool
		want []string
	}{{false, []string{"test:  go test ./...", "web:  cd web && pnpm check"}}, {true, []string{"old: true"}}} {
		task, err := s.Store.Add(store.Task{Source: src, Text: "Add it", Gates: gates.Parse([]string{"old=true"}), OwnGates: c.own})
		if err != nil {
			t.Fatal(err)
		}
		s.Store.Start(task.ID)
		if err := s.Store.Finish(task.ID, store.Done, report, ""); err != nil {
			t.Fatal(err)
		}
		var got taskView
		callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &got)
		if !slices.Equal(got.Gates, c.want) || len(got.Rounds) != 1 || len(got.Rounds[0].Gates) != 1 || got.Rounds[0].Gates[0].Name != "old" || got.Rounds[0].Gates[0].Command != "true" {
			t.Errorf("own %v: gates %q, rounds %+v", c.own, got.Gates, got.Rounds)
		}
	}
}
