package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		if out, err := execute(t, args...); err != nil || out != "kamar dev\n" {
			t.Errorf("%v = %q, %v", args, out, err)
		}
	}
}

func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"commit", "--quiet", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func TestRunShowsTheAgentAndTheGates(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
cat > /dev/null
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"Adding the file.\nMore."},{"type":"tool_use","name":"Write","input":{"file_path":"/x/y/done.txt"}}]}}'
echo hello > done.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Added done.txt.","session_id":"s-1","num_turns":2,"total_cost_usd":0.12}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := execute(t, "run", "--repo", src, "--task", "Add done.txt", "--claude", bin, "--author", "Ada <ada@example.com>",
		"--gate", "file=grep -q hello done.txt", "--gate", "true")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"committing as Ada <ada@example.com>", "  . Adding the file.\n", "  > Write done.txt\n", "agent: success in 2 turns", "says: Added done.txt.",
		"(the last one is kamar's", "  ok   file", "  ok   true", "\ndone\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}

	out, err = execute(t, "run", "--repo", src, "--task", "Add done.txt", "--claude", bin, "--author", "Ada <ada@example.com>", "--gate", "false")
	if !errors.Is(err, errQuiet) || !strings.Contains(out, "FAIL false: exit 1") || !strings.Contains(out, "\nnot done\n") {
		t.Errorf("a failing gate: %v\n%s", err, out)
	}
	if _, err := execute(t, "run", "--repo", src); err == nil {
		t.Error("a run without a task was accepted")
	}
}

func TestRunWithPRChecksTheTokenBeforeTheAgent(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ran := filepath.Join(t.TempDir(), "ran")
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ntouch "+ran+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := execute(t, "run", "--repo", src, "--task", "x", "--claude", bin, "--author", "Ada <ada@example.com>", "--pr")
	if err == nil || !strings.Contains(err.Error(), "github-token") {
		t.Errorf("a run with --pr and no token: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the agent ran before the token was checked")
	}
}

func TestIdentity(t *testing.T) {
	if id, err := identity("  Ada Lovelace <ada@example.com> "); err != nil || id.Name != "Ada Lovelace" || id.Email != "ada@example.com" {
		t.Errorf("identity = %+v, %v", id, err)
	}
	for _, bad := range []string{"Ada", "<ada@example.com>", "Ada <ada>"} {
		if _, err := identity(bad); err == nil {
			t.Errorf("identity(%q) was taken", bad)
		}
	}
}

func TestParseGates(t *testing.T) {
	gs := parseGates([]string{"test=go test ./...", "go vet ./...", "a=b=c"})
	if gs[0].Name != "test" || gs[0].Command != "go test ./..." || gs[1].Name != "go" || gs[1].Command != "go vet ./..." || gs[2].Name != "a" || gs[2].Command != "b=c" {
		t.Errorf("parseGates = %+v", gs)
	}
}
