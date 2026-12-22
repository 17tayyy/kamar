package main

import (
	"os"
	"path/filepath"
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
