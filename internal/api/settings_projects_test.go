package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// part saves a part of the repository at /code/api, as the window does.
func (k *kit) part(fields string) (int, string) {
	return k.do("POST", "/api/settings/repo", `{"source":"/code/api",`+fields+`}`)
}

func (k *kit) mustPart(fields string) {
	k.t.Helper()
	if code, body := k.part(fields); code != http.StatusOK {
		k.t.Fatalf("saving %s: %d %s", fields, code, body)
	}
}

func (k *kit) key(fields string) (int, string) {
	return k.do("POST", "/api/settings/key", `{"source":"/code/api",`+fields+`}`)
}

func (k *kit) repoSet(change func(*config.Repo)) {
	k.t.Helper()
	if err := k.s.Config.Update(func(c *config.Config) error { change(&c.Repos[0]); return nil }); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) repo() config.Repo { return k.s.Config.Get().Repos[0] }

// project is one of the window's by its name.
func (k *kit) project(name string) projectNow {
	k.t.Helper()
	v, body := k.window()
	i := slices.IndexFunc(v.Projects.Projects, func(p projectNow) bool { return p.Name == name })
	if i < 0 {
		k.t.Fatalf("no project %s: %s", name, body)
	}
	return v.Projects.Projects[i]
}

func refusedAs(body string) string {
	var v struct{ Code string }
	json.Unmarshal([]byte(body), &v)
	return v.Code
}

func TestTheWindowHasEachProjectWithItsRepositories(t *testing.T) {
	k := setup(t)
	k.pair()
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o600)
	gone := filepath.Join(t.TempDir(), "gone")
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: dir, Project: "shop", Gates: []string{"test[backend/**]=make test", "make lint"}, AutoMerge: config.AutoMergeSafe},
			{Source: "https://github.com/acme/theme", Project: "shop"}, {Source: "https://github.com/other/theme"}, {Source: gone}}
		c.Projects = []config.Project{{Name: "shop", Author: "Ada <ada@example.com>"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := repos.SetSuggestion(k.s.Store, "https://github.com/acme/theme", repos.Suggestion{State: "ready"}); err != nil {
		t.Fatal(err)
	}
	report := `{"Rounds":[{"Gates":[{"Gate":{"Name":"test"},"OK":true}]}]}`
	task, _ := k.s.Store.Add(store.Task{Source: dir, Text: "Do it"})
	k.s.Store.Begin(task.ID, "")
	if err := k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), ""); err != nil {
		t.Fatal(err)
	}

	// The first time it says only what needs no git nor the tasks, and asks for the rest behind.
	k.window()
	k.s.Settle()
	shop := k.project("shop")
	if shop.Author != "Ada <ada@example.com>" || len(shop.Repos) != 2 {
		t.Fatalf("shop = %+v", shop)
	}
	api, theme := shop.Repos[0], shop.Repos[1]
	if len(api.Gates) != 2 || api.Gates[0].Name != "test" || api.Gates[0].Command != "make test" || !slices.Equal(api.Gates[0].Paths, []string{"backend/**"}) || !api.Gates[1].Bare {
		t.Errorf("its checks = %+v", api.Gates)
	}
	if l := api.Gates[0].Last; l == nil || !l.OK || l.Task != task.ID {
		t.Errorf("how its check went = %+v", l)
	}
	if len(api.Found) == 0 || !strings.HasPrefix(api.Found[0].Command, "go ") {
		t.Errorf("what its files suggest = %+v", api.Found)
	}
	if !api.AutoMerge || api.Lines != config.DefaultAutoMergeLines || !slices.Equal(api.Protected, config.DefaultProtected) {
		t.Errorf("what goes in alone = %+v", api)
	}
	if theme.Name != "acme/theme" || theme.Proposal != "ready" || theme.AutoMerge {
		t.Errorf("the other = %+v", theme)
	}
	// It says where the proposal stands, as only the one that is ready waits for the user, and nothing once it is decided.
	for state, want := range map[string]string{"detecting": "detecting", "failed": "failed", "dismissed": ""} {
		if err := repos.SetSuggestion(k.s.Store, "https://github.com/acme/theme", repos.Suggestion{State: state}); err != nil {
			t.Fatal(err)
		}
		if got := k.project("shop").Repos[1].Proposal; got != want {
			t.Errorf("a proposal %s = %q, not %q", state, got, want)
		}
	}
	// One with no project is its own, with its name, and one kamar does not find says so.
	if p := k.project("theme"); p.Repos[0].Name != "other/theme" {
		t.Errorf("the one with no project = %+v", p)
	}
	if p := k.project("gone"); !p.Repos[0].Missing {
		t.Errorf("the one that is not there = %+v", p)
	}
	if len(api.Computers) == 0 {
		t.Error("no computer takes its tasks")
	}

	// What it reads behind says the same, so the open apps are not told of it.
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	k.s.stale("repo-seen:" + dir)
	k.s.stale("gates-last")
	k.window()
	k.s.Settle()
	if told := len(events); told != 0 {
		t.Errorf("the apps were told %d times of what did not change", told)
	}
}

func TestEachPartOfARepositoryIsSavedAlone(t *testing.T) {
	k := setup(t)
	k.pair()
	k.repoSet(func(r *config.Repo) {
		r.Verify, r.Briefs, r.Gates, r.Linear.Review = "Open it", config.BriefsAsk, []string{"test=go test ./..."}, "In review"
	})
	for _, fields := range []string{`"automerge":true`, `"lines":120`, `"protect":"backend/pay/**"`, `"gate":{"name":"lint","command":"make lint","paths":["web/**"]}`,
		`"setup":"make deps"`, `"base":"develop"`, `"issues":"linear"`, `"linear_team":"ENG"`, `"linear_project":"Shop"`} {
		k.mustPart(fields)
	}
	r := k.repo()
	if r.AutoMerge != config.AutoMergeSafe || r.AutoMergeLines != 120 || r.Setup != "make deps" || r.Base != "develop" || r.Issues != "linear" ||
		r.Linear.Team != "ENG" || r.Linear.Project != "Shop" || !slices.Equal(r.Gates, []string{"test=go test ./...", "lint[web/**]=make lint"}) {
		t.Errorf("the repository = %+v", r)
	}
	// What did not come stays, and the first path added keeps those kamar comes with.
	if r.Verify != "Open it" || r.Briefs != config.BriefsAsk || r.Linear.Review != "In review" {
		t.Errorf("what nobody changed = %+v", r)
	}
	if want := append(slices.Clone(config.DefaultProtected), "backend/pay/**"); !slices.Equal(r.AutoMergeProtected, want) {
		t.Errorf("its paths = %v, not %v", r.AutoMergeProtected, want)
	}
	// Several with commas are as many paths, and those it has already are not there twice.
	k.mustPart(`"protect":" pay/**, prices/** ,, backend/pay/**"`)
	if want := append(slices.Clone(config.DefaultProtected), "backend/pay/**", "pay/**", "prices/**"); !slices.Equal(k.repo().AutoMergeProtected, want) {
		t.Errorf("several at once = %v, not %v", k.repo().AutoMergeProtected, want)
	}
	k.mustPart(`"unprotect":"pay/**"`)
	k.mustPart(`"unprotect":"prices/**"`)
	k.mustPart(`"unprotect":"backend/pay/**"`)
	k.mustPart(`"automerge":false`)
	k.mustPart(`"gate":{"was":"lint[web/**]=make lint","paths":[]}`)
	k.mustPart(`"gate":{"was":"test=go test ./...","remove":true}`)
	if r = k.repo(); r.AutoMergeProtected != nil || r.AutoMerge != "" || !slices.Equal(r.Gates, []string{"lint=make lint"}) {
		t.Errorf("taken back = %+v", r)
	}
	// The app of before still sends all of it.
	if code, body := k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","project":"api","base":"","gates":["test=make"],"setup":"","linear":{},"release":{},"automerge":"safe"}`); code != http.StatusOK {
		t.Fatalf("the app of before: %d %s", code, body)
	}
	if r = k.repo(); r.Base != "" || r.AutoMerge != config.AutoMergeSafe || !slices.Equal(r.Gates, []string{"test=make"}) {
		t.Errorf("saved by the app of before = %+v", r)
	}
}

func TestTwoChangesOfARepositoryAtOnceAreBothKept(t *testing.T) {
	k := setup(t)
	k.pair()
	var all sync.WaitGroup
	for _, fields := range []string{`"gate":{"name":"a","command":"make a"}`, `"gate":{"name":"b","command":"make b"}`, `"protect":"a/**"`, `"protect":"b/**"`, `"setup":"make deps"`} {
		all.Add(1)
		go func() {
			defer all.Done()
			if code, body := k.part(fields); code != http.StatusOK {
				t.Errorf("%s: %d %s", fields, code, body)
			}
		}()
	}
	all.Add(1)
	go func() {
		defer all.Done()
		k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"edit_repo","arguments":{"repo":"api","base":"develop"}}}`)
	}()
	all.Wait()
	r := k.repo()
	if len(r.Gates) != 3 || !slices.Contains(r.AutoMergeProtected, "a/**") || !slices.Contains(r.AutoMergeProtected, "b/**") || r.Setup != "make deps" || r.Base != "develop" {
		t.Errorf("after all of them = %+v", r)
	}

	// Two of the same check, each made over how it was before the other.
	was := `"was":"a=make a"`
	k.mustPart(`"gate":{` + was + `,"name":"unit"}`)
	k.mustPart(`"gate":{` + was + `,"paths":["web/**"]}`)
	k.mustPart(`"gate":{"was":"b=make b","command":"make bb"}`)
	k.mustPart(`"gate":{"was":"b=make b","paths":["b/**"]}`)
	if r = k.repo(); !slices.Contains(r.Gates, "unit[web/**]=make a") || !slices.Contains(r.Gates, "b[b/**]=make bb") {
		t.Errorf("the checks changed from two places = %v", r.Gates)
	}
}

func TestWhatKamarDoesNotTakeOfAProjectSaysWhy(t *testing.T) {
	k := setup(t)
	k.pair()
	k.repoSet(func(r *config.Repo) {
		r.Gates, r.AutoMergeProtected = []string{"test=make", "lint=make lint"}, []string{"pay/**"}
	})
	before := mustJSON(t, k.repo())
	for fields, code := range map[string]string{
		`"lines":0`:                                                      "lines",
		`"protect":"a/[b"`:                                               "path",
		`"protect":"web/**, a/[b"`:                                       "path",
		`"unprotect":"pay/**"`:                                           "last_path",
		`"gate":{"name":"x","command":" "}`:                              "gate_empty",
		`"gate":{"name":"two words","command":"make"}`:                   "gate_name",
		`"gate":{"name":"x","command":"make","paths":["[a"]}`:            "path",
		`"gate":{"was":"gone=no","name":"x"}`:                            "gate_gone",
		`"gate":{"was":"lint=make lint","name":"test","command":"make"}`: "gate_there",
		`"issues":"jira"`:                                                "",
	} {
		if status, body := k.part(fields); status != http.StatusBadRequest || refusedAs(body) != code {
			t.Errorf("%s: %d %s", fields, status, body)
		}
	}
	if now := mustJSON(t, k.repo()); now != before {
		t.Errorf("what was not taken changed it: %s", now)
	}
	if _, body := k.do("POST", "/api/settings/repo", `{"source":"/code/none","base":"x"}`); refusedAs(body) != "repo_gone" {
		t.Errorf("a repository that is not there: %s", body)
	}
	os.WriteFile(k.s.Config.Path(), []byte("repos: ["), 0o600)
	if _, body := k.part(`"base":"x"`); refusedAs(body) != "file" {
		t.Errorf("with kamar.yaml broken: %s", body)
	}
}

func TestAKeyOfARepositoryIsKeptWithoutEverSayingIt(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	must := func(fields string) {
		t.Helper()
		if code, body := k.key(fields); code != http.StatusOK || strings.Contains(body, "value-of") {
			t.Fatalf("%s: %d %s", fields, code, body)
		}
	}
	must(`"new":true,"name":"PAY","value":"value-of-pay"`)
	must(`"new":true,"name":"ANTHROPIC_API_KEY","value":"value-of-another"`)
	// Its hosts and its header change apart, as from two places.
	must(`"name":"PAY","hosts":["pay.example.com"]`)
	must(`"name":"PAY","header":"x-api-key"`)
	must(`"name":"PAY","hosts":["pay.example.com","eu.example.com"]`)
	must(`"name":"PAY","value":"value-of-pay-2"`)
	keys := k.project("api").Repos[0].Keys
	if len(keys) != 2 || !keys[0].ChecksOnly || keys[1].ChecksOnly || keys[1].Header != "x-api-key" || len(keys[1].Hosts) != 2 || keys[1].Updated == nil || time.Since(*keys[1].Updated) > time.Minute {
		t.Errorf("the keys = %+v", keys)
	}
	if env, _ := k.s.Vault.Env("/code/api"); env["PAY"] != "value-of-pay-2" {
		t.Error("its new value was not kept")
	}
	for fields, code := range map[string]string{
		`"new":true,"name":"PAY","value":"value-of-x"`:                             "key_there",
		`"new":true,"name":"pay","value":"value-of-x"`:                             "key_name",
		`"new":true,"name":"OTHER","value":" "`:                                    "key_empty",
		`"name":"OTHER","hosts":["a.example.com"]`:                                 "key_gone",
		`"name":"PAY","hosts":["*.example.com"]`:                                   "host",
		`"name":"PAY","header":"a b c"`:                                            "header",
		`"new":true,"name":"OTHER","value":"value-of-x","hosts":["example.com/a"]`: "host",
	} {
		if status, body := k.key(fields); status != http.StatusBadRequest || refusedAs(body) != code || strings.Contains(body, "value-of") {
			t.Errorf("%s: %d %s", fields, status, body)
		}
	}
	must(`"name":"PAY","remove":true`)
	if keys = k.project("api").Repos[0].Keys; len(keys) != 1 || len(k.s.Config.Get().SecretUses("/code/api")) != 0 {
		t.Errorf("after taking one out = %+v", keys)
	}
	if _, body := k.window(); strings.Contains(body, "value-of") {
		t.Error("the window says what a key is")
	}
}

func TestAProjectChangesItsNameAndWhoSigns(t *testing.T) {
	k := setup(t)
	k.pair()
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "/code/web", Project: "web"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	change := func(body string) (int, string) { return k.do("POST", "/api/settings/project", body) }
	if code, body := change(`{"name":"api","rename":"Shop / API"}`); code != http.StatusOK {
		t.Fatalf("a new name: %d %s", code, body)
	}
	if code, body := change(`{"name":"Shop / API","author":"Ada <ada@example.com>"}`); code != http.StatusOK {
		t.Fatalf("who signs: %d %s", code, body)
	}
	if p := k.project("Shop / API"); p.Author != "Ada <ada@example.com>" || p.Repos[0].Source != "/code/api" {
		t.Errorf("the project = %+v", p)
	}
	for body, code := range map[string]string{
		`{"name":"web","rename":"Shop / API"}`: "project_there",
		`{"name":"api","rename":"x"}`:          "project_gone",
		`{"name":"web","author":"Ada"}`:        "author",
	} {
		if status, said := change(body); status != http.StatusBadRequest || refusedAs(said) != code {
			t.Errorf("%s: %d %s", body, status, said)
		}
	}
}
