package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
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
	if got, _ := os.ReadFile(filepath.Join(brain, "remotes.yaml")); !strings.Contains(string(got), "- storefronts\n") {
		t.Errorf("remotes.yaml after linking:\n%s", got)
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
