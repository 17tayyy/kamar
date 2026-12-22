package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

func TestKamarsBuildsComeFromGitHubComWithoutAnotherGitHubsToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	was := config.GitHubNow()
	t.Cleanup(func() { github.Use(was) })
	path, err := github.TokenFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.WriteSecret(path, "ghp_x"); err != nil {
		t.Fatal(err)
	}
	for web, want := range map[string]github.Client{
		"":                           {Token: "ghp_x", API: config.PublicGitHubAPI},
		"https://github.example.com": {API: config.PublicGitHubAPI},
	} {
		github.Use(config.GitHub{Web: web})
		if got, err := updateClient(t.Context(), config.Update{}, github.Repo{Owner: "17tayyy", Name: "kamar"}); err != nil || got != want {
			t.Errorf("with GitHub at %q, the builds come through %+v, %v", web, got, err)
		}
	}
}

func TestEachCommandWorksWithTheGitHubOfKamarYAML(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	was := config.GitHubNow()
	t.Cleanup(func() { github.Use(was) })
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kamar.yaml"), []byte("github:\n  web: https://github.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := newRootCmd()
	root.SetArgs([]string{"version"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := config.GitHubNow().Web; got != "https://github.example.com" {
		t.Errorf("the command works with %s", got)
	}
}

func TestDoctorAsksNoGitHubWhileKamarYAMLCannotBeRead(t *testing.T) {
	w := newDoctorWorld(t)
	asked := 0
	gh := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		asked++
		rw.WriteHeader(http.StatusUnauthorized)
	}))
	defer gh.Close()
	was := config.GitHubNow()
	t.Cleanup(func() { github.Use(was) })
	github.Use(config.GitHub{Web: gh.URL})
	if err := os.WriteFile(filepath.Join(w.config, "kamar", "kamar.yaml"), []byte("github: {web: https://github.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := execute(t, "doctor", "--listen", "127.0.0.1:0")
	if err != errQuiet || asked != 0 {
		t.Errorf("doctor = %v, and it asked GitHub %d times", err, asked)
	}
	for _, want := range []string{"warn  GitHub: not asked: kamar.yaml", "fix: fix kamar.yaml first", "FAIL  kamar.yaml: "} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor's output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "does not take the token") {
		t.Errorf("doctor blames the token:\n%s", out)
	}
}
