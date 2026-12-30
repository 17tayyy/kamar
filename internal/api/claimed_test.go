package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/everyfield"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// A field added to ClaimedTask, or to the settings of a task it carries, that kamar's server does not fill as it hands
// a task to a computer would reach it empty.
func TestTheServerHandsAComputerEveryFieldOfATask(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	k := setup(t)
	k.pair()
	no, src := false, "https://github.com/acme/api.git"
	k.s.Config.Update(func(c *config.Config) error {
		c.Address, c.Strange.Language = "https://kamar.example.com", "español"
		c.Projects = []config.Project{{Name: "Acme", Author: "Ada <ada@example.com>"}}
		c.Repos = []config.Repo{{Source: src, Project: "Acme", Setup: "make setup", Verify: "run it", Fixes: &no, Public: true,
			MCP:     []config.MCPServer{{Name: "docs", Type: config.MCPHTTP, URL: "https://example.com/mcp"}},
			Secrets: []secretproxy.Use{{Name: "PAYMENTS_KEY", Hosts: []string{"api.example.com"}}}}}
		return nil
	})
	token, _ := github.TokenFile()
	os.MkdirAll(filepath.Dir(token), 0o700)
	os.WriteFile(token, []byte("ghp_mine\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: github.TokenFile}}
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	for _, name := range []string{"API_KEY", "PAYMENTS_KEY"} {
		if err := k.s.Vault.Set(src, name, "a secret value"); err != nil {
			t.Fatal(err)
		}
	}
	notes := func(context.Context, store.Task) map[string]string {
		return map[string]string{"projects/api/note.md": "a note"}
	}
	k.s.BrainFor, k.s.PreferencesFor, k.s.DecisionsFor, k.s.NoteWordsFor = notes, notes, notes, notes
	k.s.NotesFor = func(context.Context, store.Task) memory.Work {
		return memory.Work{Text: "notes", Paths: []string{"projects/api/note.md"}, Repo: "api"}
	}
	k.s.ShelvesFor = func(context.Context, store.Task) []string { return []string{"api"} }
	k.s.ShelfNotesFor = func(context.Context, store.Task) map[string]memory.NoteCopy {
		return map[string]memory.NoteCopy{"projects/api/note.md": {}}
	}
	if _, err := k.s.Store.Add(store.Task{Source: src, Text: "x", Machine: "desk", ReportOnly: true}); err != nil {
		t.Fatal(err)
	}
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token string }
	json.Unmarshal([]byte(body), &got)
	k.token = got.Token
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	var c Claimed
	if err := json.Unmarshal([]byte(body), &c); err != nil || len(c.Tasks) != 1 {
		t.Fatalf("the computer got %s", body)
	}
	// Pull is only of the task that reviews a pull request: see the test below.
	missing := slices.DeleteFunc(everyfield.Empty(c.Tasks[0]), func(f string) bool { return f == "Pull" })
	if len(missing) > 0 {
		t.Errorf("the server hands a task without its %v", missing)
	}
}

// The review of a pull request of someone else runs their code: the computer gets what to review, and no secret.
func TestTheServerHandsAComputerAReviewWithItsPullRequestAndNoSecret(t *testing.T) {
	k := setup(t)
	k.pair()
	src := "https://github.com/acme/api.git"
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: src, Secrets: []secretproxy.Use{{Name: "PAYMENTS_KEY", Hosts: []string{"api.example.com"}}}}}
		return nil
	})
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	for _, name := range []string{"API_KEY", "PAYMENTS_KEY"} {
		if err := k.s.Vault.Set(src, name, "a secret value"); err != nil {
			t.Fatal(err)
		}
	}
	added, err := k.s.Store.AddPullReview(store.Task{Source: src, Text: "Review", Machine: "desk"},
		store.PullReview{Repo: "acme/api", Number: 8, SHA: "abc", Base: "main", Ask: json.RawMessage(`{"repo":"acme/api","number":8,"head_sha":"abc"}`)}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token string }
	json.Unmarshal([]byte(body), &got)
	k.token = got.Token
	if _, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); strings.Contains(body, added.ID) {
		t.Fatalf("a computer whose kamar cannot review got the review: %s", body)
	}
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1,"reviews":true}`)
	var c Claimed
	if err := json.Unmarshal([]byte(body), &c); err != nil || len(c.Tasks) != 1 {
		t.Fatalf("the computer got %s", body)
	}
	if p := c.Tasks[0].Pull; p == nil || p.Number != 8 || p.HeadSHA != "abc" {
		t.Errorf("the review came without its pull request: %+v", p)
	}
	if strings.Contains(body, "a secret value") || strings.Contains(body, "API_KEY") || strings.Contains(body, "PAYMENTS_KEY") {
		t.Errorf("the review came with a secret of its project: %s", body)
	}
}
