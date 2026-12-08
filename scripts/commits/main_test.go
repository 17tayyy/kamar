package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// repo makes a repository whose main has a commit that breaks the convention, as an old one may, and a branch off it
// with a commit of each subject.
func repo(t *testing.T, subjects ...string) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	run(t, dir, "config", "user.name", "test")
	run(t, dir, "config", "user.email", "test@example.com")
	run(t, dir, "commit", "-q", "--allow-empty", "-m", "Initial commit")
	run(t, dir, "checkout", "-qb", "work")
	for _, s := range subjects {
		run(t, dir, "commit", "-q", "--allow-empty", "-m", s+"\n\nWhy it changed.")
	}
	return dir
}

func TestCommitsThatFollowTheConventionPass(t *testing.T) {
	dir := repo(t, "feat(api): the pager waits", "fix: `make app` builds again", "refactor(web)!: drop the old page", "Merge branch 'main' into work",
		"Uncommitted work of the agent", "Add remaining changes")
	msg, err := check(dir, "main")
	if err != nil || msg != "the 6 commits since main follow the convention" {
		t.Fatalf("%q %v", msg, err)
	}
}

func TestAnEmptyBranchPasses(t *testing.T) {
	if _, err := check(repo(t), "main"); err != nil {
		t.Fatal(err)
	}
}

func TestCommitsOutsideTheConventionFailAndAreNamed(t *testing.T) {
	dir := repo(t, "feat(api): fine", "Fix the pager", "feature: not a type", "fix(api):no space", "fix(api): ", "[needs human] fix: a prefix", "fix(api): The pager")
	_, err := check(dir, "main")
	if err == nil {
		t.Fatal("passed")
	}
	for _, want := range []string{"6 of the 7 commits since main", " Fix the pager", " feature: not a type", " fix(api):no space", " [needs human] fix: a prefix", " fix(api): The pager",
		"type(scope): description"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "fine") {
		t.Errorf("names a good commit:\n%v", err)
	}
}

func TestAnUnknownBaseFails(t *testing.T) {
	if _, err := check(repo(t, "fix: x"), "origin/nowhere"); err == nil || !strings.Contains(err.Error(), "fetch it") {
		t.Fatalf("%v", err)
	}
}
