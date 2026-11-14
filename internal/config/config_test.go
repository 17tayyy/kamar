package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFile(t *testing.T) {
	c, err := LoadFile(write(t, `
linear:
  label: Agent
repos:
  - source: git@github.com:acme/api.git
    gates: ["test=go test ./...", "go vet ./..."]
    linear:
      team: ENG
      project: API
      started: In Progress
      review: In Review
  - source: /code/web
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Linear.Label != "Agent" || len(c.Repos) != 2 || c.Repos[0].Linear.Team != "ENG" || c.Repos[0].Linear.Review != "In Review" || len(c.Repos[0].Gates) != 2 {
		t.Errorf("config = %+v", c)
	}
	if c, err := LoadFile(filepath.Join(t.TempDir(), "none.yaml")); err != nil || c.Linear.Label != "kamar" || len(c.Repos) != 0 {
		t.Errorf("a missing file: %+v, %v", c, err)
	}
	if c, err := LoadFile(write(t, "")); err != nil || c.Linear.Label != "kamar" {
		t.Errorf("an empty file: %+v, %v", c, err)
	}
	if _, err := LoadFile(write(t, "repos:\n  - source: x\n    gate: [y]\n")); err == nil || !strings.Contains(err.Error(), "gate") {
		t.Errorf("a misspelt field: %v", err)
	}
	if _, err := LoadFile(write(t, "repos:\n  - gates: [y]\n")); err == nil || !strings.Contains(err.Error(), "no source") {
		t.Errorf("a repo without a source: %v", err)
	}
	t.Setenv("HOME", "/home/ada")
	if c, err := LoadFile(write(t, "repos:\n  - source: ~/code/api\n")); err != nil || c.Repos[0].Source != "/home/ada/code/api" {
		t.Errorf("a source in the home folder: %+v, %v", c.Repos, err)
	}
}

func TestReadSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "linear-token")
	if _, err := ReadSecret(path, "make one"); err == nil || !strings.Contains(err.Error(), "make one") {
		t.Errorf("a missing secret: %v", err)
	}
	os.WriteFile(path, []byte("lin_api_x\n"), 0o644)
	if _, err := ReadSecret(path, ""); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("a secret others can read: %v", err)
	}
	os.Chmod(path, 0o600)
	if s, err := ReadSecret(path, ""); err != nil || s != "lin_api_x" {
		t.Errorf("ReadSecret = %q, %v", s, err)
	}
}
