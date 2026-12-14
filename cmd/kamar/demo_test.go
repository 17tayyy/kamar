package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDemoEndsDoneWithALocalPullRequest runs kamar demo as a person would, with no claude and no git identity of
// theirs, and no network to reach: what it needs it brings.
func TestDemoEndsDoneWithALocalPullRequest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("KAMAR_DATA", filepath.Join(home, "data"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	dir := filepath.Join(t.TempDir(), "demo")
	out, err := execute(t, "demo", "--dir", dir)
	if err != nil {
		t.Fatalf("kamar demo: %v\n%s", err, out)
	}
	for _, want := range []string{"The task the planner made of it:", "**Done when**", "round 1\n", "  FAIL test: exit 1", "round 2\n",
		"  ok   test", "review: approved.", "tried it end to end: ran sh greet.sh Ada", "\ndone\n",
		"draft pull request #1: file://" + filepath.Join(dir, "pulls", "1.md")} {
		if !strings.Contains(out, want) {
			t.Errorf("kamar demo's output lacks %q:\n%s", want, out)
		}
	}
	pr, err := os.ReadFile(filepath.Join(dir, "pulls", "1.md"))
	if err != nil || !strings.Contains(string(pr), "## Review") || !strings.Contains(string(pr), "- test: `sh test.sh` passed") {
		t.Errorf("the pull request: %v\n%s", err, pr)
	}
	// The user's own kamar is left as it was.
	for _, path := range []string{filepath.Join(home, "data"), filepath.Join(home, ".config", "kamar")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("the demo touched %s: %v", path, err)
		}
	}
}
