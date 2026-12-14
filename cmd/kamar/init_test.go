package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
)

// repoWith is a git repository with files.
func repoWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := source(t)
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestInitWritesAValidEntryWithTheGatesOfAGoAndANodeRepository(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	goRepo := repoWith(t, map[string]string{"go.mod": "module example.com/hello\n\ngo 1.22\n", "hello.go": "package hello\n"})
	nodeRepo := repoWith(t, map[string]string{"package.json": `{"name":"hello","scripts":{"lint":"eslint .","test":"node --test"}}`,
		"package-lock.json": "{}"})
	for _, c := range []struct {
		dir, setup string
		gates      []string
	}{
		{goRepo, "go mod download", []string{"vet=go vet ./...", "test=go test ./..."}},
		{nodeRepo, "npm ci", []string{"lint=npm run lint", "test=npm run test"}},
	} {
		// It runs from a folder inside the repository, as a person may.
		inside := filepath.Join(c.dir, "sub")
		if err := os.MkdirAll(inside, 0o755); err != nil {
			t.Fatal(err)
		}
		out, err := executeIn(t, "y\n", "init", inside)
		if err != nil {
			t.Fatalf("init %s: %v\n%s", c.dir, err, out)
		}
		shown := strings.Index(out, "repos:")
		asked := strings.Index(out, "Save it? [y/N]")
		if shown < 0 || asked < shown || !strings.Contains(out, "- "+c.gates[0]) || !strings.Contains(out, "Saved in ") {
			t.Errorf("init did not show the entry before saving it:\n%s", out)
		}
	}
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "kamar.yaml")
	cfg, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("kamar.yaml is not valid: %v", err)
	}
	if len(cfg.Repos) != 2 {
		t.Fatalf("kamar.yaml has %d repositories: %+v", len(cfg.Repos), cfg.Repos)
	}
	for i, want := range []struct {
		dir, setup string
		gates      []string
	}{
		{goRepo, "go mod download", []string{"vet=go vet ./...", "test=go test ./..."}},
		{nodeRepo, "npm ci", []string{"lint=npm run lint", "test=npm run test"}},
	} {
		r := cfg.Repos[i]
		root, _ := filepath.EvalSymlinks(want.dir)
		if got, _ := filepath.EvalSymlinks(r.Source); got != root || r.Setup != want.setup || !reflect.DeepEqual(r.Gates, want.gates) {
			t.Errorf("entry %d = %+v, want %s with %q and %q", i, r, root, want.setup, want.gates)
		}
		for _, g := range gates.Parse(r.Gates) {
			if strings.Contains(g.Name, " ") || g.Command == "" {
				t.Errorf("gate %q does not read as one", g.Name)
			}
		}
	}
}

func TestInitAsksBeforeSavingAndKeepsWhatAnEntryHad(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := repoWith(t, map[string]string{"go.mod": "module x\n"})
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "kamar.yaml")

	out, err := executeIn(t, "\n", "init", dir)
	if err != nil || !strings.Contains(out, "Not saved.") {
		t.Fatalf("init answered no = %v\n%s", err, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("init without a yes wrote kamar.yaml: %v", err)
	}

	root, _ := filepath.EvalSymlinks(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("repos:\n  - source: "+root+"\n    gates: [\"old\"]\n    verify: run it\n    public: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err = execute(t, "init", "--yes", dir); err != nil || !strings.Contains(out, "already has") {
		t.Fatalf("init --yes = %v\n%s", err, out)
	}
	cfg, err := config.LoadFile(path)
	if err != nil || len(cfg.Repos) != 1 {
		t.Fatalf("kamar.yaml = %+v, %v", cfg.Repos, err)
	}
	if r := cfg.Repos[0]; !reflect.DeepEqual(r.Gates, []string{"vet=go vet ./...", "test=go test ./..."}) || r.Verify != "run it" || !r.Public {
		t.Errorf("the entry became %+v", r)
	}
}

func TestInitRefusesAFolderOutsideGit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := execute(t, "init", "--yes", t.TempDir()); err == nil || !strings.Contains(err.Error(), "not in a git repository") {
		t.Errorf("init outside git: %v", err)
	}
}
