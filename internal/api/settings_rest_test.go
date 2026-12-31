package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/vault"
)

func (k *kit) yaml() string {
	k.t.Helper()
	b, err := os.ReadFile(k.s.Config.Path())
	if err != nil {
		k.t.Fatal(err)
	}
	return string(b)
}

func TestEachSettingOfTheFoldOfARepositoryIsSavedAlone(t *testing.T) {
	k := setup(t)
	k.pair()
	k.repoSet(func(r *config.Repo) { r.Setup = "make"; r.Verify = "make dev" })
	for _, c := range []struct {
		fields string
		is     func(config.Repo) bool
	}{
		{`"project":" shop "`, func(r config.Repo) bool { return r.Project == "shop" }},
		{`"public":true`, func(r config.Repo) bool { return r.Public }},
		{`"fixes":false`, func(r config.Repo) bool { return r.Fixes != nil && !*r.Fixes }},
		{`"briefs":"ask"`, func(r config.Repo) bool { return r.Briefs == config.BriefsAsk }},
		{`"linear_started":"Doing"`, func(r config.Repo) bool { return r.Linear.Started == "Doing" }},
		{`"linear_review":"Review"`, func(r config.Repo) bool { return r.Linear.Review == "Review" }},
		{`"ready":false`, func(r config.Repo) bool { return r.Ready != nil && !*r.Ready }},
		{`"verify":"open it"`, func(r config.Repo) bool { return r.Verify == "open it" }},
		{`"release":{"tags":"app-*"}`, func(r config.Repo) bool { return r.Release.Tags == "app-*" }},
		{`"release":{"branch":"live"}`, func(r config.Repo) bool { return r.Release.Branch == "live" }},
		{`"release":{"on_merge":true}`, func(r config.Repo) bool { return r.Release.OnMerge != nil && *r.Release.OnMerge }},
		{`"release":{"notify":false}`, func(r config.Repo) bool { return r.Release.Notify != nil && !*r.Release.Notify }},
		{`"release":{"sections":{"add":["Steps to deploy"]}}`, func(r config.Repo) bool { return slices.Equal(r.Release.Sections, []string{"Steps to deploy"}) }},
		{`"release":{"files":{"add":["scripts/**"]}}`, func(r config.Repo) bool { return slices.Equal(r.Release.Files, []string{"scripts/**"}) }},
	} {
		before := k.repo()
		k.mustPart(c.fields)
		if now := k.repo(); !c.is(now) {
			t.Errorf("%s left %+v", c.fields, now)
		} else if now.Setup != before.Setup || now.Release.Tags != before.Release.Tags && !strings.Contains(c.fields, "tags") {
			t.Errorf("%s changed more than its own: %+v", c.fields, now)
		}
	}
	if r := k.project("shop").Repos[0]; !r.Public || r.Fixes || r.Ready || r.Release.Notify || !r.Release.OnMerge || r.Release.OnMergeUsual || r.Briefs != "ask" {
		t.Errorf("the window has %+v", r)
	}
	// Back as they come, kamar.yaml says nothing of them.
	k.mustPart(`"fixes":true,"ready":true,"public":false,"release":{"on_merge":false,"notify":true}`)
	if r := k.repo(); r.Fixes != nil || r.Ready != nil || r.Release.OnMerge != nil || r.Release.Notify != nil {
		t.Errorf("what is as it comes is written: %+v", r)
	}
	for _, word := range []string{"fixes:", "ready:", "notify:", "on_merge:"} {
		if strings.Contains(k.yaml(), word) {
			t.Errorf("kamar.yaml says %s", word)
		}
	}
	if code, body := k.part(`"project":" "`); code != http.StatusBadRequest || refusedAs(body) != "project_empty" {
		t.Errorf("no project = %d %s", code, body)
	}
}

func TestTheListsOfARepositoryKeepTwoChangesAtOnce(t *testing.T) {
	k := setup(t)
	k.pair()
	var all sync.WaitGroup
	for _, fields := range []string{`"release":{"sections":{"add":["Deploy"]}}`, `"release":{"sections":{"add":["Risks"]}}`, `"release":{"files":{"add":["db/**"]}}`,
		`"deps":{"add":["mise.toml"]}`, `"deps":{"drop":["go.sum"]}`} {
		all.Go(func() { k.part(fields) })
	}
	all.Wait()
	r := k.repo()
	slices.Sort(r.Release.Sections)
	if !slices.Equal(r.Release.Sections, []string{"Deploy", "Risks"}) || !slices.Equal(r.Release.Files, []string{"db/**"}) {
		t.Errorf("production shows %+v", r.Release)
	}
	if !slices.Contains(r.Deps, "mise.toml") || slices.Contains(r.Deps, "go.sum") || !slices.Contains(r.Deps, "uv.lock") {
		t.Errorf("what makes the copy again = %v", r.Deps)
	}
	// With none left they are the usual ones, which kamar.yaml does not say.
	drop, _ := json.Marshal(r.Deps)
	k.mustPart(`"deps":{"drop":` + string(drop) + `}`)
	if r := k.repo(); r.Deps != nil || !slices.Equal(k.project(r.InProject()).Repos[0].Deps, config.DefaultDeps) {
		t.Errorf("emptied = %v", r.Deps)
	}
}

func TestAnMCPServerChangesWithoutLosingWhatIsNotTouchedNorSayingItsValues(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	mustRefuse := func(fields, want string) {
		t.Helper()
		if code, body := k.part(`"mcp":` + fields); code != http.StatusBadRequest || refusedAs(body) != want || strings.Contains(body, "made-up") {
			t.Errorf("%s = %d %s, not %s", fields, code, body, want)
		}
	}
	k.mustPart(`"mcp":{"name":" errors ","type":"http","url":"https://errors.example.com/mcp","set":{"Authorization":"Bearer ${ERRORS_TOKEN}","X-Api-Key":"made-up-value"}}`)
	k.mustPart(`"mcp":{"name":"docs","type":"stdio","command":"npx","args":["-y","docs"],"set":{"DOCS_KEY":"made-up-env"}}`)
	k.mustPart(`"mcp":{"was":"errors","url":"https://eu.example.com/mcp"}`)
	k.mustPart(`"mcp":{"was":"errors","name":"faults"}`)
	k.mustPart(`"mcp":{"was":"docs","args":["docs","--read-only"]}`)
	want := map[string]string{"Authorization": "Bearer ${ERRORS_TOKEN}", "X-Api-Key": "made-up-value"}
	m := k.repo().MCP[0]
	if m.Name != "faults" || m.URL != "https://eu.example.com/mcp" || len(m.Headers) != 2 || m.Headers["Authorization"] != want["Authorization"] || m.Headers["X-Api-Key"] != want["X-Api-Key"] {
		t.Fatalf("the server = %+v", m)
	}
	if d := k.repo().MCP[1]; d.Env["DOCS_KEY"] != "made-up-env" || !slices.Equal(d.Args, []string{"docs", "--read-only"}) {
		t.Fatalf("the other = %+v", d)
	}

	// The window has the names, which key is missing and no value, not even one that is only named.
	_, body := k.window()
	if strings.Contains(body, "made-up") || strings.Contains(body, "Bearer ${") {
		t.Errorf("the window says a value: %s", body)
	}
	r := k.project(k.repo().InProject()).Repos[0]
	if !slices.Equal(r.MCP[0].Names, []string{"Authorization", "X-Api-Key"}) || !slices.Equal(r.MCP[0].Missing, []string{"ERRORS_TOKEN"}) || !slices.Equal(r.MCP[1].Names, []string{"DOCS_KEY"}) {
		t.Errorf("the window has %+v", r.MCP)
	}
	if code, body := k.key(`"new":true,"name":"ERRORS_TOKEN","value":"made-up-token"`); code != http.StatusOK {
		t.Fatalf("saving the key = %d %s", code, body)
	}
	if r := k.project(k.repo().InProject()).Repos[0]; len(r.MCP[0].Missing) != 0 {
		t.Errorf("with its key it still misses %v", r.MCP[0].Missing)
	}

	// One is written whole again, whatever its capitals, or taken out: the other stays.
	k.mustPart(`"mcp":{"was":"faults","set":{"x-api-key":"made-up-again"}}`)
	if h := k.repo().MCP[0].Headers; len(h) != 2 || h["x-api-key"] != "made-up-again" || h["Authorization"] == "" {
		t.Errorf("one written again = %v", h)
	}
	k.mustPart(`"mcp":{"was":"faults","unset":["x-api-key"]}`)
	if h := k.repo().MCP[0].Headers; len(h) != 1 || h["Authorization"] == "" {
		t.Errorf("one taken out = %v", h)
	}

	mustRefuse(`{"name":"docs","type":"http","url":"https://a.example.com"}`, "mcp_there")
	mustRefuse(`{"was":"faults","name":"docs"}`, "mcp_there")
	mustRefuse(`{"was":"gone","url":"https://a.example.com"}`, "mcp_gone")
	mustRefuse(`{"name":"two words","type":"http","url":"https://a.example.com"}`, "mcp_name")
	mustRefuse(`{"was":"faults","url":"errors.example.com"}`, "mcp_url")
	mustRefuse(`{"was":"docs","command":" "}`, "mcp_command")
	mustRefuse(`{"name":"new","url":"https://a.example.com"}`, "mcp_type")
	mustRefuse(`{"was":"faults","set":{"two words":"made-up"}}`, "mcp_pair")
	mustRefuse(`{"was":"faults","set":{"X-Key":"${made-up}"}}`, "mcp_key")

	k.mustPart(`"mcp":{"was":"faults","remove":true}`)
	k.mustPart(`"mcp":{"was":"docs","remove":true}`)
	if r := k.repo(); r.MCP != nil {
		t.Errorf("taken out = %+v", r.MCP)
	}
}

func gitFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return dir
}

func TestRepositoriesAreAddedAsTheWindowHasThemAndRemovedOneByOne(t *testing.T) {
	// The repositories are out of the home, also where the temporary folder is in it, as a task of kamar's has it.
	t.Setenv("HOME", t.TempDir())
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	read := make(chan struct{})
	k.s.Detector = func(ctx context.Context, source, base string) (factory.RepoSetup, error) {
		<-read
		return factory.RepoSetup{Setup: "make", Verify: "open it", Gates: []factory.SetupGate{{Name: "test", Command: "make test", Paths: []string{"web/**"}, Why: "the CI runs it"}}}, nil
	}
	type answer struct {
		Added []struct {
			Project string
			Repo    repoNow
		}
	}
	add := func(sources ...string) (answer, int, string) {
		t.Helper()
		in, _ := json.Marshal(map[string]any{"sources": sources})
		code, body := k.do("POST", "/api/settings/repos/add", string(in))
		var out answer
		json.Unmarshal([]byte(body), &out)
		return out, code, body
	}
	one := gitFolder(t)
	got, code, body := add(one)
	if code != http.StatusOK || len(got.Added) != 1 || got.Added[0].Repo.Source != one || got.Added[0].Repo.Proposal != "detecting" || got.Added[0].Project == "" {
		t.Fatalf("adding one = %d %s", code, body)
	}
	two, three := gitFolder(t), gitFolder(t)
	// One that is there already does not stop the others.
	if got, code, body := add(one, two, three); code != http.StatusOK || len(got.Added) != 2 {
		t.Errorf("adding several = %d %s", code, body)
	}
	for want, sources := range map[string][]string{"repo_there": {one}, "source": {"not/a/path"}, "source_empty": {" "}} {
		if _, code, body := add(sources...); code != http.StatusBadRequest || refusedAs(body) != want {
			t.Errorf("adding %v = %d %s, not %s", sources, code, body, want)
		}
	}

	// The proposal comes with what it has, once it is read.
	close(read)
	name := got.Added[0].Project
	waitFor(t, "the proposal", func() bool { return k.project(name).Repos[0].Proposal == "ready" })
	if p := k.project(name).Repos[0].Proposed; p == nil || p.Setup != "make" || p.Verify != "open it" || len(p.Gates) != 1 || p.Gates[0].Why == "" {
		t.Errorf("the proposal = %+v", p)
	}
	decide := func(fields string) (int, string) {
		return k.do("POST", "/api/settings/repos/suggestion", `{"source":"`+one+`",`+fields+`}`)
	}
	if code, body := decide(`"action":"accept","setup":"make deps","verify":"","gates":[]`); code != http.StatusOK {
		t.Fatalf("accepting = %d %s", code, body)
	}
	if r := k.project(name).Repos[0]; r.Setup != "make deps" || r.Verify != "" || len(r.Gates) != 0 || r.Proposal != "" || r.Proposed != nil {
		t.Errorf("accepted as it was left = %+v", r)
	}
	if code, body := decide(`"action":"accept"`); code != http.StatusNotFound || refusedAs(body) != "no_proposal" {
		t.Errorf("accepting twice = %d %s", code, body)
	}

	// A project is its repositories: the last one takes it with it, and with it the keys that have addresses.
	i := slices.IndexFunc(k.s.Config.Get().Repos, func(r config.Repo) bool { return r.Source == one })
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos[i].Secrets = []secretproxy.Use{{Name: "PAY_KEY", Hosts: []string{"pay.example.com"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"PAY_KEY", "OTHER_KEY"} {
		if err := k.s.Vault.Set(one, key, "made-up"); err != nil {
			t.Fatal(err)
		}
	}
	// The answer has only which one: what the MCP servers of the others are sent stays here.
	k.repoSet(func(r *config.Repo) {
		r.MCP = []config.MCPServer{{Name: "faults", Type: config.MCPHTTP, URL: "https://errors.example.com", Headers: map[string]string{"X-Key": "made-up-value"}}}
	})
	drop := func() (int, string) { return k.do("POST", "/api/settings/repos/drop", `{"source":"`+one+`"}`) }
	if code, body := drop(); code != http.StatusOK || strings.TrimSpace(body) != `{"source":"`+one+`"}` {
		t.Fatalf("removing = %d %s", code, body)
	}
	if code, body := drop(); code != http.StatusBadRequest || refusedAs(body) != "repo_gone" || strings.Contains(body, "made-up-value") {
		t.Errorf("removing it twice = %d %s", code, body)
	}
	v, _ := k.window()
	for _, p := range v.Projects.Projects {
		if p.Name == name || len(p.Repos) == 0 {
			t.Errorf("there is still %+v", p)
		}
	}
	if len(k.s.Config.Get().Repos) != 3 {
		t.Errorf("it took more than its own: %+v", k.s.Config.Get().Repos)
	}
	if left, _ := k.s.Vault.List(one); len(left) != 1 || left[0].Name != "OTHER_KEY" {
		t.Errorf("the keys left = %+v", left)
	}
}

// signedProjects has api, web and docs, a repository each but web, which has two, and who signs in each.
func signedProjects(t *testing.T) *kit {
	k := setup(t)
	k.pair()
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "/code/web"}, config.Repo{Source: "/code/shop", Project: "web"}, config.Repo{Source: "/code/docs"})
		c.Projects = []config.Project{{Name: "api", Author: "Ada <ada@example.com>"}, {Name: "web", Author: "Bo <bo@example.com>"}, {Name: "docs", Author: "Cy <cy@example.com>"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k *kit) signers() string {
	var out []string
	for _, p := range k.s.Config.Get().Projects {
		out = append(out, p.Name+": "+p.Author)
	}
	return strings.Join(out, ", ")
}

func TestTheLastRepositoryTakenOutTakesWhoSignsInItsProject(t *testing.T) {
	for _, way := range []string{"drop", "remove"} {
		t.Run(way, func(t *testing.T) {
			k := signedProjects(t)
			out := func(source string) {
				t.Helper()
				if code, body := k.do("POST", "/api/settings/repos/"+way, `{"source":"`+source+`"}`); code != http.StatusOK {
					t.Fatalf("taking out %s = %d %s", source, code, body)
				}
			}
			out("/code/api")
			if got := k.signers(); got != "web: Bo <bo@example.com>, docs: Cy <cy@example.com>" {
				t.Errorf("without the only one of api: %s", got)
			}
			if y := k.yaml(); strings.Contains(y, "ada@example.com") {
				t.Errorf("kamar.yaml still says who signed:\n%s", y)
			}
			out("/code/web")
			if got := k.signers(); !strings.Contains(got, "web: Bo") {
				t.Errorf("web has another repository and lost who signs: %s", got)
			}
			// The name is free: another project takes it with its own who signs.
			if code, body := k.do("POST", "/api/settings/project", `{"name":"docs","rename":"api"}`); code != http.StatusOK {
				t.Fatalf("taking its name = %d %s", code, body)
			}
			if p := k.project("api"); p.Author != "Cy <cy@example.com>" || p.Repos[0].Source != "/code/docs" {
				t.Errorf("the project of that name = %+v", p)
			}
		})
	}
}

func TestTheLastRepositoryMovedTakesWhoSignsInTheProjectItLeaves(t *testing.T) {
	k := signedProjects(t)
	k.mustPart(`"project":"web"`)
	if got := k.signers(); got != "web: Bo <bo@example.com>, docs: Cy <cy@example.com>" {
		t.Errorf("after moving the only one of api: %s", got)
	}
	if y := k.yaml(); strings.Contains(y, "ada@example.com") {
		t.Errorf("kamar.yaml still says who signed:\n%s", y)
	}
	// Back in a project of that name, nobody signs in it until the user says who.
	k.mustPart(`"project":"api"`)
	if p := k.project("api"); p.Author != "" {
		t.Errorf("who signs came back: %+v", p)
	}
	if got := k.signers(); !strings.Contains(got, "web: Bo") {
		t.Errorf("web kept two repositories and lost who signs: %s", got)
	}
	// Saved again where it is, nothing goes.
	if code, body := k.do("POST", "/api/settings/repo", `{"source":"/code/docs","project":"docs","public":true}`); code != http.StatusOK || !strings.Contains(k.signers(), "docs: Cy") {
		t.Errorf("staying = %d %s, %s", code, body, k.signers())
	}
}

func TestAProjectTakesANameLeftWithWhoSigned(t *testing.T) {
	k := signedProjects(t)
	// As a kamar.yaml written by hand, or by a kamar that left it when the last repository went.
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Projects = append(c.Projects, config.Project{Name: "old", Author: "Di <di@example.com>"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", "/api/settings/project", `{"name":"docs","rename":"old"}`); code != http.StatusOK {
		t.Fatalf("taking the name = %d %s", code, body)
	}
	if got := k.signers(); got != "api: Ada <ada@example.com>, web: Bo <bo@example.com>, old: Cy <cy@example.com>" {
		t.Errorf("who signs = %s", got)
	}
}

func TestEachMergeShipsIsSavedAsTheRepositoryKamarFollowsComes(t *testing.T) {
	k := setup(t)
	k.pair()
	from, _ := k.s.Config.Get().Update.From()
	k.repoSet(func(r *config.Repo) { r.GitHub = from })
	for channel, usual := range map[string]bool{config.UpdateReleases: false, config.UpdateMain: true} {
		k.s.Config.Follow(func(config.Update) string { return channel })
		for _, on := range []bool{!usual, usual} {
			k.mustPart(`"release":{"on_merge":` + strconv.FormatBool(on) + `}`)
			v, _ := k.window()
			now, said := v.Projects.Projects[0].Repos[0].Release, k.repo().Release.OnMerge
			if now.OnMerge != on || now.OnMergeUsual != usual || (said == nil) != (on == usual) {
				t.Errorf("with %s, turned to %v: the window has %+v and kamar.yaml says %v", channel, on, now, said)
			}
		}
	}
}

func TestARepositoryIsNotAddedTwiceByItsAddressAndItsFolder(t *testing.T) {
	k := setup(t)
	k.pair()
	home := t.TempDir()
	t.Setenv("HOME", home)
	folder := filepath.Join(home, "api")
	for _, args := range [][]string{{"init", "-q", folder}, {"-C", folder, "remote", "add", "origin", "git@github.com:Acme/api.git"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	const address = "https://github.com/acme/api.git"
	for _, first := range []string{address, folder} {
		k.s.Config.Update(func(c *config.Config) error {
			c.Repos = []config.Repo{{Source: first, Project: "acme"}}
			return nil
		})
		for _, again := range []string{address, folder} {
			if code, body := k.do("POST", "/api/settings/repos/add", `{"sources":["`+again+`"]}`); code != http.StatusBadRequest || refusedAs(body) != "repo_there" {
				t.Errorf("with %s, adding %s = %d %s", first, again, code, body)
			}
		}
		if _, body := k.do("GET", "/api/settings/found", ""); !strings.Contains(body, `"source":"`+folder+`"`) || strings.Contains(body, `"added":false`) {
			t.Errorf("with %s, found %s", first, body)
		}
	}
}
