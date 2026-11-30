package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardsFromTheCommandLine(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	yaml := "repos:\n  - source: https://github.com/acme/api\nerror_trackers:\n  - name: prod\n    url: https://errors.example\n    token: ERRORS_TOKEN\n"
	if err := os.WriteFile(filepath.Join(cfg, "kamar", "kamar.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "guards", "--local"); err != nil || !strings.Contains(out, "no guards yet") {
		t.Fatalf("guards with none = %q, %v", out, err)
	}
	out, err := execute(t, "guard", "add", "--local", "--name", "Red main", "--kind", "ci")
	if err != nil || !strings.Contains(out, "Red main  [on] when the CI of main goes red, on every repository: makes a task that starts on its own, 1 a day") {
		t.Fatalf("add ci = %q, %v", out, err)
	}
	out, err = execute(t, "guard", "add", "--local", "--name", "New error", "--kind", "errors", "--source", "prod", "--repo", "api")
	if err != nil || !strings.Contains(out, "when a new error in prod, on acme/api: makes a task that asks for your OK, 3 a day") {
		t.Fatalf("add errors = %q, %v", out, err)
	}
	if out, err = execute(t, "guard", "edit", "--local", "new error", "--notify"); err != nil || !strings.Contains(out, "only tells you") {
		t.Fatalf("edit = %q, %v", out, err)
	}
	if out, err = execute(t, "guard", "add", "--local", "--name", "Stale", "--kind", "stale_pulls", "--days", "2"); err != nil || !strings.Contains(out, "sits idle for 2 days") {
		t.Fatalf("add stale = %q, %v", out, err)
	}
	if out, err = execute(t, "guard", "off", "--local", "Stale"); err != nil || !strings.Contains(out, "[off]") {
		t.Fatalf("off = %q, %v", out, err)
	}
	if out, err = execute(t, "guards", "--local"); err != nil || strings.Count(out, "\n") != 3 {
		t.Fatalf("guards = %q, %v", out, err)
	}
	if out, err = execute(t, "guard", "rm", "--local", "Stale"); err != nil || out != "removed\n" {
		t.Fatalf("rm = %q, %v", out, err)
	}
}
