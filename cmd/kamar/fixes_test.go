package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// openingPublisher opens the pull requests it is given, keeping the last.
type openingPublisher struct{ pr github.PR }

func (p *openingPublisher) Push(context.Context, repo.Worktree) error { return nil }

func (p *openingPublisher) Public(context.Context) (bool, error) { return false, nil }

func (p *openingPublisher) OpenPR(_ context.Context, pr github.PR) (github.Opened, error) {
	p.pr = pr
	return github.Opened{Number: 4, URL: "https://github.com/acme/api/pull/4"}, nil
}

// Publishing a task by hand, as kamar publish and the publish_task of kamar mcp do through k.exec, follows the fixes
// setting of its repository in kamar.yaml.
func TestATaskPublishedByHandFollowsItsRepositorysFixes(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "kamar"), 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "repos:\n  - source: /code/api\n    fixes: false\n  - source: /code/web\n"
	if err := os.WriteFile(filepath.Join(dir, "kamar", "kamar.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	k, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	report, _ := json.Marshal(factory.Report{ID: "x", NeedsHuman: true, Why: "it needs a look", Commits: []string{"Fix it"},
		Worktree: repo.Worktree{Branch: "kamar/x-eng-5", Base: "origin/main"}, Rounds: []factory.Round{{Number: 1}}})
	for source, links := range map[string]bool{"/code/api": false, "/code/web": true, "/code/other": true} {
		task, err := k.store.Add(store.Task{Source: source, Issue: "ENG-5", Text: "Fix it", WantsPR: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := k.store.Finish(task.ID, store.NeedsHuman, report, ""); err != nil {
			t.Fatal(err)
		}
		task, _ = k.store.Get(task.ID)
		p := &openingPublisher{}
		e := k.exec(cfg, factory.Factory{})
		e.Publisher = func(context.Context, string) (factory.Publisher, error) { return p, nil }
		if _, err := e.Publish(context.Background(), task); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s, the pull request:\n%s", source, p.pr.Body)
		if strings.Contains(p.pr.Body, "Fixes ENG-5") != links || !strings.Contains(p.pr.Body, "Fix it") {
			t.Errorf("%s: fixes %v, the pull request says:\n%s", source, links, p.pr.Body)
		}
	}
}
