package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/wong/memory/repos"
	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

const fontsNote = "---\nname: font-licences\ndescription: Every storefront ships the licence of its fonts\nkind: pitfall\nscope: project:storefronts\n" +
	"tags: [fonts, licences]\nsources:\n  - file:shop/web/fonts.css\n---\n\nBody.\n"

const shopRemotes = "# by hand\nacme/shop:\n  project: shop\n  dir: shop\n  also: [storefronts, missing]\n"

// sharedWorld is shelfWorld with its repository on GitHub, as remotes says it, and a note on the shelf storefronts.
func sharedWorld(t *testing.T, remotes string) (repo, brain string) {
	t.Helper()
	repo, brain = shelfWorld(t, "")
	if out, err := exec.Command("git", "-C", repo, "remote", "add", "origin", "git@github.com:acme/shop.git").CombinedOutput(); err != nil {
		t.Fatalf("git remote: %v\n%s", err, out)
	}
	files := map[string]string{"projects/storefronts/font-licences.md": fontsNote, "projects/storefronts/MEMORY.md": "- index\n",
		"projects/shop/fonts-cache.md": "---\nname: fonts-cache\ndescription: The fonts are cached for a year\nkind: decision\nscope: project:shop\nsources:\n  - file:shop/web/fonts.css\n---\n\nBody.\n",
		"remotes.yaml":                 remotes}
	// The search scores a note by how rare its words are on its shelf, so the shelf has others.
	for i := range 20 {
		name := fmt.Sprintf("checkout-%d", i)
		files["projects/storefronts/"+name+".md"] = "---\nname: " + name + "\ndescription: How the checkout of every storefront works\nkind: reference\nscope: project:storefronts\n---\n\nBody.\n"
	}
	for p, content := range files {
		p = filepath.Join(brain, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo, brain
}

func TestASessionGetsTheNotesOfTheShelvesItsRepositoryShares(t *testing.T) {
	alone := "acme/shop:\n  project: shop\n  dir: shop\nacme/other:\n  project: other\n  dir: other\n  also: [storefronts]\n"
	for name, c := range map[string]struct {
		remotes string
		want    bool
	}{"with also": {shopRemotes, true}, "without it": {alone, false}} {
		t.Run(name, func(t *testing.T) {
			repo, _ := sharedWorld(t, c.remotes)
			for _, agent := range []string{"claude", "codex", "cursor", "opencode"} {
				in, _ := json.Marshal(map[string]any{"session_id": "s-" + agent, "cwd": repo, "tool_name": "Edit",
					"tool_input": map[string]string{"file_path": filepath.Join(repo, "web", "fonts.css")}})
				out, err := executeIn(t, string(in), "hook", "pre-tool-use", "--agent", agent)
				if err != nil {
					t.Fatal(err)
				}
				if agent != "opencode" && !json.Valid([]byte(out)) {
					t.Errorf("%s: the answer is not one JSON object:\n%s", agent, out)
				}
				if !strings.Contains(out, "fonts-cache") || strings.Contains(out, "font-licences") != c.want {
					t.Errorf("%s: on a file the shared note cites, want it %v:\n%s", agent, c.want, out)
				}
				if again, _ := executeIn(t, string(in), "hook", "pre-tool-use", "--agent", agent); strings.Contains(again, "font") {
					t.Errorf("%s: the notes came twice:\n%s", agent, again)
				}
			}
			if got := say(t, repo, "s2", "which licences do the fonts need?"); strings.Contains(got, "font-licences") != c.want {
				t.Errorf("on a message about the shared note, want it %v:\n%s", c.want, got)
			}
			start, err := executeIn(t, `{"session_id":"s3","cwd":"`+repo+`"}`, "hook", "session-start")
			if err != nil || strings.Contains(start, "~/.wong/projects/storefronts/MEMORY.md") != c.want {
				t.Errorf("at the start, want the shared shelf %v: %v\n%s", c.want, err, start)
			}
			if strings.Contains(start, "projects/missing") {
				t.Errorf("the session hears of a shelf the brain does not have:\n%s", start)
			}
		})
	}
}

func TestASessionHearsWhichOfTwoDecisionsRules(t *testing.T) {
	repo, brain := sharedWorld(t, shopRemotes)
	os.WriteFile(filepath.Join(brain, "projects", "storefronts", "font-licences.md"), []byte(strings.Replace(fontsNote, "kind: pitfall", "kind: decision", 1)), 0o644)
	const marked = "projects/storefronts/font-licences.md), superseded in this project by no-licences"
	answers := func(session string) string {
		t.Helper()
		in, _ := json.Marshal(map[string]any{"session_id": session, "cwd": repo, "tool_name": "Edit", "tool_input": map[string]string{"file_path": filepath.Join(repo, "web", "fonts.css")}})
		onFile, err := executeIn(t, string(in), "hook", "pre-tool-use")
		if err != nil || !json.Valid([]byte(onFile)) {
			t.Fatalf("on a file: %v\n%s", err, onFile)
		}
		return onFile + "\n" + say(t, repo, session+"-says", "which licences do the fonts need?")
	}
	if got := answers("before"); strings.Count(got, "font-licences") < 2 || strings.Contains(got, "superseded") {
		t.Errorf("with no decision of the project's own:\n%s", got)
	}
	os.WriteFile(filepath.Join(brain, "projects", "shop", "no-licences.md"), []byte("---\nname: no-licences\ndescription: The fonts of the shop go alone\nkind: decision\n"+
		"scope: project:shop\nsupersedes: [font-licences]\napplies_to: [web/fonts.css]\n---\n\nBody.\n"), 0o644)
	if got := answers("after"); strings.Count(got, marked) != 2 {
		t.Errorf("on the file and on the message, want the shared decision marked:\n%s", got)
	}
}

func TestATasksAgentHearsWhichOfTwoDecisionsRules(t *testing.T) {
	files := map[string]string{
		"remotes.yaml": "acme/api:\n  project: acme\n  dir: api\n  also: [common]\n",
		"projects/common/charges-round-down.md": "---\nname: charges-round-down\ndescription: Every charge rounds down\nkind: decision\nscope: project:common\n" +
			"sources: [file:api/internal/pay/charge.go]\napplies_to: [internal/pay/**]\n---\n\nBody.\n",
		"projects/acme/charges-round-up.md": "---\nname: charges-round-up\ndescription: The charges of the API round up\nkind: decision\nscope: project:acme\n" +
			"sources: [file:api/internal/pay/charge.go]\nsupersedes: [charges-round-down]\napplies_to: [internal/pay/**]\n---\n\n" +
			"In this project it takes the place of the shared decision [[charges-round-down]].\n",
	}
	for name, learn := range map[string]bool{"with learn on": true, "with learn off": false} {
		t.Run(name, func(t *testing.T) {
			st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			for p, content := range files {
				if _, err := st.PutBrain(p, []byte(content), "", "pc", "push"); err != nil {
					t.Fatal(err)
				}
			}
			s, ctx := &strange.Strange{Store: st, Config: config.Fixed(config.Config{Learn: &learn})}, t.Context()
			task := store.Task{Source: "https://github.com/acme/api.git", Text: "Edit charge.go"}
			state, _ := runTaskOn(t, func(ft *factory.Task) {
				ft.Shelves, ft.RepoName = s.ShelvesFor(ctx, task), "api"
				ft.Brain, ft.Decisions, ft.ShelfNotes = s.BrainFor(ctx, task), s.DecisionsFor(ctx, task), s.ShelfNotesFor(ctx, task)
			})
			got := readState(t, state, "hook-1-1")
			if !strings.Contains(got, "charges-round-down.md), superseded in this project by charges-round-up") || strings.Count(got, "superseded") != 1 {
				t.Errorf("want the project's decision, and the shared one marked with it:\n%s", got)
			}
			if strings.Contains(got, "does not exist") {
				t.Errorf("the project's decision comes as if its link were broken:\n%s", got)
			}
		})
	}
}

const aloneRemotes = "acme/shop:\n  project: shop\n  dir: shop\n"

// endOnServer ends sessions of repo connected to a server, which calls asked before it answers each request.
func endOnServer(t *testing.T, repo string, asked func(path string)) (st *store.Store, end func(session string)) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	conf := config.Fixed(config.Config{})
	kamar := (&api.Server{Store: st, Data: t.TempDir(), Config: conf, Strange: &strange.Strange{Store: st, Config: conf}}).Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked(r.URL.Path)
		kamar.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	_, token, _ := st.AddDevice("desk (worker)")
	cfg, _ := config.Dir()
	os.WriteFile(filepath.Join(cfg, "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)
	return st, func(session string) {
		t.Helper()
		if out, err := executeIn(t, `{"session_id":"`+session+`","cwd":"`+repo+`"}`, "hook", "session-end"); err != nil || out != "" {
			t.Fatalf("session end: %v\n%s", err, out)
		}
	}
}

func TestTheEndOfASessionHoldsTheBrainOnlyToWriteAndSendIt(t *testing.T) {
	for name, remotes := range map[string]string{"with also": shopRemotes, "without it": aloneRemotes} {
		t.Run(name, func(t *testing.T) {
			repo, brain := sharedWorld(t, remotes)
			state, err := statePath(brain)
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			held := map[string]bool{}
			_, end := endOnServer(t, repo, func(path string) {
				mu.Lock()
				defer mu.Unlock()
				held[path] = fileExists(state + ".lock")
			})
			end("s1")
			if got, asked := held["/api/brain/utility"]; !asked || got {
				t.Errorf("the brain is held while the server says the utility of the notes: %v", held)
			}
			if !held["/api/brain/push"] {
				t.Errorf("the brain goes up without being held: %v", held)
			}
			if got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml")); string(got) != remotes {
				t.Errorf("remotes.yaml after the session:\n%s", got)
			}
			if fileExists(state + ".lock") {
				t.Error("the session's end left the brain held")
			}
		})
	}
}

func TestTheEndOfASessionKeepsAnAlsoThatArrivesMeanwhile(t *testing.T) {
	repo, brain := sharedWorld(t, aloneRemotes)
	arrives := false
	st, end := endOnServer(t, repo, func(path string) {
		if arrives && path == "/api/brain/utility" {
			// Another sync of this computer, such as kamar worker's, brings what was written on another one.
			if _, _, err := serverOf(brain).Pull(t.Context()); err != nil {
				t.Errorf("the other sync: %v", err)
			}
		}
	})
	end("s1")
	f, err := st.BrainFile("remotes.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutBrain("remotes.yaml", []byte(shopRemotes), f.Sha, "laptop", "push"); err != nil {
		t.Fatal(err)
	}
	arrives = true
	end("s2")
	if got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml")); string(got) != shopRemotes {
		t.Errorf("remotes.yaml here:\n%s", got)
	}
	if f, err := st.BrainFile("remotes.yaml"); err != nil || string(f.Content) != shopRemotes {
		t.Errorf("remotes.yaml on the server: %v\n%s", err, f.Content)
	}
}

func TestTheEndOfASessionAndLinkingKeepAlso(t *testing.T) {
	repo, brain := sharedWorld(t, shopRemotes)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	conf := config.Fixed(config.Config{})
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir(), Config: conf, Strange: &strange.Strange{Store: st, Config: conf}}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	cfg, _ := config.Dir()
	os.WriteFile(filepath.Join(cfg, "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)

	if out, err := executeIn(t, `{"session_id":"s1","cwd":"`+repo+`"}`, "hook", "session-end"); err != nil || out != "" {
		t.Fatalf("session end: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml")); string(got) != shopRemotes {
		t.Errorf("remotes.yaml after the session:\n%s", got)
	}
	if f, err := st.BrainFile("remotes.yaml"); err != nil || string(f.Content) != shopRemotes {
		t.Errorf("remotes.yaml on the server: %v\n%s", err, f.Content)
	}

	t.Chdir(repo)
	if out, err := executeIn(t, "", "link", "--project", "store"); err != nil {
		t.Fatalf("link: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml")); !strings.Contains(string(got), "project: store\n") ||
		!strings.Contains(string(got), "also: [storefronts, missing]\n") {
		t.Errorf("remotes.yaml after linking:\n%s", got)
	}
}

// brainGit runs git in a brain and gives what it says.
func brainGit(t *testing.T, brain string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", brain, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestTheEndOfASessionCommitsRemotesWithAlso(t *testing.T) {
	for name, followed := range map[string]bool{"a brain git follows whole": true, "remotes.yaml still out of git": false} {
		t.Run(name, func(t *testing.T) {
			for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"} {
				t.Setenv(k, v)
			}
			repo, brain := sharedWorld(t, shopRemotes)
			brainGit(t, brain, "init", "--quiet")
			if followed {
				brainGit(t, brain, "add", "-A")
				brainGit(t, brain, "commit", "--quiet", "-m", "start")
			}
			end := func(session string) {
				t.Helper()
				if out, err := executeIn(t, `{"session_id":"`+session+`","cwd":"`+repo+`"}`, "hook", "session-end"); err != nil || out != "" {
					t.Fatalf("session end: %v\n%s", err, out)
				}
				if got := brainGit(t, brain, "show", "HEAD:remotes.yaml"); got != strings.TrimSpace(shopRemotes) {
					t.Errorf("remotes.yaml in git after %s:\n%s", session, got)
				}
				if got := brainGit(t, brain, "status", "--porcelain"); got != "" {
					t.Errorf("git has changes left after %s:\n%s", session, got)
				}
			}
			os.WriteFile(filepath.Join(brain, "projects", "shop", "new.md"), []byte(strings.ReplaceAll(fontsNote, "font-licences", "new")), 0o644)
			end("s1")
			if got := brainGit(t, brain, "log", "-3", "--format=%s", "--", "projects/shop/new.md"); got != "session s1 in shop" {
				t.Errorf("the session's note was committed by %q", got)
			}
			before := brainGit(t, brain, "rev-list", "--count", "HEAD")
			end("s2")
			if got := brainGit(t, brain, "rev-list", "--count", "HEAD"); got != before {
				t.Errorf("a session that changed nothing left %s commits, not %s", got, before)
			}
			if followed {
				if got := brainGit(t, brain, "log", "--format=%s", "--", "remotes.yaml"); got != "start" {
					t.Errorf("remotes.yaml was committed again as it was: %s", got)
				}
			}
		})
	}
}

// strip writes a brain's remotes.yaml as wong does.
func strip(t *testing.T, brain string) {
	t.Helper()
	if err := repos.WriteRemotes(brain, repos.Registry{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml")); strings.Contains(string(got), "also") {
		t.Fatalf("wong keeps also now, and kamar has nothing to put back:\n%s", got)
	}
}

func TestAlsoOutlivesARunThatIsCut(t *testing.T) {
	repo, brain := sharedWorld(t, shopRemotes)
	remotes := func() string {
		got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml"))
		return string(got)
	}
	cut := func() {
		h := holdRemotes(t.Context(), brain, 0, true)
		if !h.held() {
			t.Fatal("nothing else holds the brain, and it could not be held")
		}
		strip(t, brain)
		h.release()
	}
	cut()
	if _, err := executeIn(t, `{"session_id":"s2","cwd":"`+repo+`"}`, "hook", "session-end"); err != nil || remotes() != shopRemotes {
		t.Errorf("after the session that followed: %v\n%s", err, remotes())
	}
	cut()
	unlock, err := lockBrain(t.Context(), brain, 0)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if remotes() != shopRemotes {
		t.Errorf("a sync would send remotes.yaml as the cut run left it:\n%s", remotes())
	}
	// Once put back, it is the user's again: what they take out stays out.
	const alone = "acme/shop:\n  project: shop\n  dir: shop\n"
	os.WriteFile(filepath.Join(brain, "remotes.yaml"), []byte(alone), 0o644)
	if _, err := executeIn(t, `{"session_id":"s3","cwd":"`+repo+`"}`, "hook", "session-end"); err != nil || remotes() != alone {
		t.Errorf("an also the user took out came back: %v\n%s", err, remotes())
	}
}

func TestARunCutAsItWritesLosesNoRepository(t *testing.T) {
	const both = shopRemotes + "acme/tools:\n  also: [storefronts]\n"
	for name, alive := range map[string]bool{"once the brain is free": false, "while its lock is still there": true} {
		t.Run(name, func(t *testing.T) {
			repo, brain := sharedWorld(t, both)
			path := filepath.Join(brain, "remotes.yaml")
			cut := holdRemotes(t.Context(), brain, 0, true)
			if err := os.Truncate(path, 0); err != nil {
				t.Fatal(err)
			}
			if !alive {
				cut.release()
			}
			next := holdRemotes(t.Context(), brain, 0, true)
			if next.held() == alive {
				t.Fatalf("the next run holds the brain: %v", next.held())
			}
			if err := repos.WriteRemotes(brain, repos.Registry{"shop": {repo}}); err != nil {
				t.Fatal(err)
			}
			if err := next.restore(); err != nil {
				t.Fatal(err)
			}
			next.release()
			var got, want map[string]memory.Remote
			content, _ := os.ReadFile(path)
			if yaml.Unmarshal([]byte(both), &want) != nil || yaml.Unmarshal(content, &got) != nil || !maps.EqualFunc(got, want, memory.Remote.Equal) {
				t.Errorf("remotes.yaml after the run that followed:\n%s", content)
			}
		})
	}
}

func TestTwoSessionsThatEndAtOnceKeepAlso(t *testing.T) {
	_, brain := sharedWorld(t, shopRemotes)
	first := holdRemotes(t.Context(), brain, 0, true)
	strip(t, brain)
	second := holdRemotes(t.Context(), brain, 0, true)
	if second.held() {
		t.Fatal("two runs hold the brain")
	}
	// The first ends, and only then does the second one write.
	for i, h := range []*heldRemotes{first, second} {
		strip(t, brain)
		if err := h.restore(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml")); string(got) != shopRemotes {
			t.Errorf("after run %d of 2:\n%s", i+1, got)
		}
		h.release()
	}
}

func TestTidyLeavesASharedNoteAProjectTookThePlaceOf(t *testing.T) {
	_, brain := sharedWorld(t, shopRemotes)
	for name, old := range map[string]string{"no-licences": "font-licences", "fonts-no-cache": "fonts-cache"} {
		note := "---\nname: " + name + "\ndescription: The fonts of the shop\nkind: decision\nscope: project:shop\nsupersedes: [" + old + "]\n---\n\nBody.\n"
		os.WriteFile(filepath.Join(brain, "projects", "shop", name+".md"), []byte(note), 0o644)
	}
	out := mustRun(t, "--brain", brain, "tidy")
	if !strings.Contains(out, "projects/shop/fonts-cache.md (superseded by projects/shop/fonts-no-cache.md)") || strings.Contains(out, "font-licences.md (superseded") {
		t.Errorf("tidy would archive a note other projects read, or not one its own shelf replaced:\n%s", out)
	}
}

func TestATasksAgentHearsOfTheNotesOfASharedShelf(t *testing.T) {
	state, _ := runTaskOn(t, func(ft *factory.Task) {
		ft.Shelves = []string{"acme", "otro", "missing"}
		ft.Brain = map[string]string{"projects/acme/cobro-redondea.md": pitfallNote, "projects/otro/nota-de-otro-proyecto.md": otherShelfNote}
	})
	got := readState(t, state, "hook-1-1")
	if own, shared := strings.Index(got, "cobro-redondea"), strings.Index(got, "nota-de-otro-proyecto"); own < 0 || shared < own {
		t.Errorf("the agent did not hear of its project's note and then of the shared one:\n%s", got)
	}
}
