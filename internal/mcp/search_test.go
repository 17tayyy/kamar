package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/search"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheFourSearchesOfTheBrainOrderAlike(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	srv := &Server{Store: s, Config: config.Fixed(config.Config{}), Version: "test"}
	dir := t.TempDir()
	put := func(name, front, body string) {
		t.Helper()
		content := "---\nname: " + name + "\n" + front + "scope: project:shop\n---\n\n" + body + "\n"
		if _, err := s.PutBrain("projects/shop/"+name+".md", []byte(content), "", "pc", "push"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "projects", "shop"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "projects", "shop", name+".md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i, topic := range []string{"logging", "metrics", "queues", "emails", "exports", "caching", "uploads", "fonts", "billing", "auth"} {
		put(fmt.Sprintf("%s-%02d", topic, i), "description: Something about "+topic+"\nkind: pitfall\ntags: ["+topic+"]\n",
			strings.Repeat("The "+topic+" of the shop. ", 10))
	}
	put("deploy-checklist", "description: The steps of a release to production\nkind: decision\ntags: [release]\n",
		"Run the migración by hand before tagging, then watch the CI of the tag.")
	put("migraciones-a-mano", "description: Las migraciones se lanzan a mano\nkind: decision\nkeys: [alembic]\n", "Nunca al arrancar.")
	put("git-hooks-lentos", "description: Pre-commit hooks are slow on a cold cache\nkind: pitfall\ntags: [git]\n", "Install them once.")
	put("ci-cache", "description: The CI cache is lost when the lockfile changes\nkind: pitfall\ntags: [ci, tooling]\n",
		"The key is the hash of the lockfile, so the CI starts cold.")
	const query = "la migracion de alembic rompe git y el ci"

	var fromSearch []string
	var found struct {
		Notes []struct{ Name string }
	}
	callOK(t, srv, "search_notes", `{"query":"`+query+`","shelf":"shop"}`, &found)
	for _, n := range found.Notes {
		fromSearch = append(fromSearch, n.Name)
	}

	g, err := graph.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var fromCLI []string
	for _, h := range g.Search(query, "shop") {
		fromCLI = append(fromCLI, h.Name)
	}

	ranked, err := wongmemory.RankFolder(dir, "projects/shop", search.Query{Text: query, Repo: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	var fromHook []string
	for _, r := range ranked {
		if r.Relevant() {
			fromHook = append(fromHook, r.Note.Name)
		}
	}

	block := memory.Brain{Store: s}.ForWork([]string{"shop"}, "shop", query)
	var fromTask []string
	for _, m := range regexp.MustCompile(`(?m)^(?:### |- )([a-z0-9-]+) \(`).FindAllStringSubmatch(block, -1) {
		fromTask = append(fromTask, m[1])
	}
	if len(fromTask) > len(fromHook) {
		fromTask = fromTask[:len(fromHook)]
	}

	want := []string{"migraciones-a-mano", "git-hooks-lentos", "deploy-checklist", "ci-cache"}
	if !slices.Equal(fromSearch, want) {
		t.Errorf("search_notes found %v, not %v", fromSearch, want)
	}
	for name, got := range map[string][]string{"kamar note search": fromCLI, "the hook of each message": fromHook, "the block of a task": fromTask} {
		if !slices.Equal(got, fromSearch) {
			t.Errorf("%s ordered %v, and search_notes %v", name, got, fromSearch)
		}
	}
}
