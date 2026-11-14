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

func TestDigestsAndStrange(t *testing.T) {
	c, err := LoadFile(write(t, `
strange:
  model: opus
  language: Spanish
digests:
  - name: morning
    at: "09:00"
    days: [mon, tue, wed, thu, fri]
    ask: Everything since the last one.
  - name: pulse
    every: 4h
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Strange.Model != "opus" || c.Strange.Language != "Spanish" || len(c.Digests) != 2 || len(c.Digests[0].Days) != 5 || c.Digests[1].Every != "4h" {
		t.Errorf("config = %+v", c)
	}
	for yaml, want := range map[string]string{
		"digests:\n  - at: '09:00'\n":                                        "no name",
		"digests:\n  - name: a\n":                                            "either",
		"digests:\n  - name: a\n    at: '09:00'\n    every: 4h\n":            "either",
		"digests:\n  - name: a\n    at: '9am'\n":                             "09:00",
		"digests:\n  - name: a\n    at: '09:00'\n    days: [monday]\n":       "mon, tue",
		"digests:\n  - name: a\n    every: 5m\n":                             "at least 15m",
		"digests:\n  - name: a\n    every: 4h\n    days: [mon]\n":            "goes with",
		"digests:\n  - name: a\n    every: 4h\n  - name: a\n    every: 2h\n": "two digests",
	} {
		if _, err := LoadFile(write(t, yaml)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", yaml, err, want)
		}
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
