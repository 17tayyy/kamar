package main

import (
	"os"
	"os/exec"
	"path/filepath"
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

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func manifestOf(v string) string { return `{"name": "demo", "version": "` + v + `"}` }

// repo makes a repository whose main has the plugin at 1.2.0, and a branch off it.
func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	run(t, dir, "config", "user.name", "test")
	run(t, dir, "config", "user.email", "test@example.com")
	write(t, dir, manifest, manifestOf("1.2.0"))
	write(t, dir, "plugin/skills/demo/SKILL.md", "one\n")
	write(t, dir, "README.md", "readme\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "base")
	run(t, dir, "checkout", "-qb", "work")
	return dir
}

func commit(t *testing.T, dir string) {
	t.Helper()
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "change")
}

func TestOutsidePluginPasses(t *testing.T) {
	dir := repo(t)
	write(t, dir, "README.md", "changed\n")
	commit(t, dir)
	if _, err := check(dir, "main"); err != nil {
		t.Fatal(err)
	}
}

func TestPluginChangeWithoutBumpFails(t *testing.T) {
	dir := repo(t)
	write(t, dir, "plugin/skills/demo/SKILL.md", "two\n")
	commit(t, dir)
	_, err := check(dir, "main")
	if err == nil {
		t.Fatal("passed a change to plugin/ that kept the version")
	}
	for _, want := range []string{"plugin/skills/demo/SKILL.md", `"version": "1.2.1"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message lacks %q:\n%v", want, err)
		}
	}
}

func TestUncommittedAndNewFilesCount(t *testing.T) {
	dir := repo(t)
	write(t, dir, "plugin/hooks/hooks.json", "{}\n")
	_, err := check(dir, "main")
	if err == nil || !strings.Contains(err.Error(), "plugin/hooks/hooks.json") {
		t.Fatalf("an untracked file under plugin/ went unseen: %v", err)
	}
}

func TestPluginChangeWithBumpPasses(t *testing.T) {
	dir := repo(t)
	write(t, dir, "plugin/skills/demo/SKILL.md", "two\n")
	write(t, dir, manifest, manifestOf("1.3.0"))
	commit(t, dir)
	if _, err := check(dir, "main"); err != nil {
		t.Fatal(err)
	}
}

func TestLowerVersionFails(t *testing.T) {
	dir := repo(t)
	write(t, dir, manifest, manifestOf("1.1.9"))
	commit(t, dir)
	_, err := check(dir, "main")
	if err == nil || !strings.Contains(err.Error(), `"version": "1.2.1"`) {
		t.Fatalf("a lower version passed or named the wrong next one: %v", err)
	}
}

func TestBaseMovedOnComparesWithFork(t *testing.T) {
	dir := repo(t)
	run(t, dir, "checkout", "-q", "main")
	write(t, dir, manifest, manifestOf("2.0.0"))
	commit(t, dir)
	run(t, dir, "checkout", "-q", "work")
	write(t, dir, "README.md", "changed\n")
	commit(t, dir)
	if _, err := check(dir, "main"); err != nil {
		t.Fatalf("a branch that does not touch plugin/ failed because main moved on: %v", err)
	}
}

func TestMarketplaceVersionMustMatch(t *testing.T) {
	dir := repo(t)
	write(t, dir, marketplace, `{"plugins": [{"name": "demo", "source": "./plugin", "version": "1.1.0"}]}`)
	commit(t, dir)
	_, err := check(dir, "main")
	if err == nil || !strings.Contains(err.Error(), marketplace) {
		t.Fatalf("a marketplace.json with another version passed: %v", err)
	}
	write(t, dir, marketplace, `{"plugins": [{"name": "demo", "source": "./plugin", "version": "1.2.0"}]}`)
	if _, err := check(dir, "main"); err != nil {
		t.Fatal(err)
	}
	write(t, dir, marketplace, `{"plugins": [{"name": "demo", "source": "./plugin"}]}`)
	if _, err := check(dir, "main"); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownBaseFails(t *testing.T) {
	dir := repo(t)
	if _, err := check(dir, "nowhere/main"); err == nil {
		t.Fatal("passed without a base to compare with")
	}
}

func TestCompare(t *testing.T) {
	order := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2",
		"1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.1.0", "1.10.0", "2.0.0"}
	for i := 0; i+1 < len(order); i++ {
		a, err := parseVersion(order[i])
		if err != nil {
			t.Fatal(err)
		}
		b, err := parseVersion(order[i+1])
		if err != nil {
			t.Fatal(err)
		}
		if compare(a, b) >= 0 || compare(b, a) <= 0 {
			t.Errorf("%s should come before %s", order[i], order[i+1])
		}
	}
	a, _ := parseVersion("1.0.0+build.1")
	b, _ := parseVersion("1.0.0+build.2")
	if compare(a, b) != 0 {
		t.Error("build metadata counted in the order")
	}
	for _, bad := range []string{"1.0", "1.0.0.0", "01.0.0", "1.x.0", "1.0.0-", ""} {
		if _, err := parseVersion(bad); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
}
