//go:build linux

package factory

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestWhatATrialLeftRunningStopsButTheUsersClaude(t *testing.T) {
	dir := t.TempDir()
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	// A script, not a link to sleep: where sleep is a multicall coreutils, as in Ubuntu 26.04, a link named claude
	// refuses to run.
	claude := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(claude, []byte("#!/bin/sh\nwhile true; do sleep 0.05; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(bin string) (*exec.Cmd, chan struct{}) {
		cmd := exec.Command(bin, "30")
		cmd.Dir = filepath.Join(dir)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		return cmd, done
	}
	server, serverDone := start(sleep)
	user, userDone := start(claude)
	defer server.Process.Kill()
	defer user.Process.Kill()
	execed(t, server, user)
	stopProcessesIn(dir, false)
	select {
	case <-serverDone:
	case <-time.After(5 * time.Second):
		t.Error("what the agent left running still runs")
	}
	select {
	case <-userDone:
		t.Errorf("the user's Claude Code was stopped: %v (pid %d)", user.ProcessState, user.Process.Pid)
	default:
	}
}

func TestWhatACutRoundLeftStopsWithItsAgentButTheUsersClaude(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nwhile true; do sleep 0.05; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(args ...string) (*exec.Cmd, chan struct{}) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		return cmd, done
	}
	agent, agentDone := start("-p", "--output-format", "stream-json")
	user, userDone := start("--resume", "s1")
	defer agent.Process.Kill()
	defer user.Process.Kill()
	execed(t, agent, user)
	if stopProcessesIn(dir, false); func() bool {
		select {
		case <-agentDone:
			return true
		default:
			return false
		}
	}() {
		t.Fatal("after a round that ended, its agent's Claude Code was stopped")
	}
	if err := stopCutRound(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	select {
	case <-agentDone:
	case <-time.After(5 * time.Second):
		t.Error("the agent of the cut round still runs")
	}
	select {
	case <-userDone:
		t.Error("the user's Claude Code was stopped")
	default:
	}
}

func TestWhatTheUsersClaudeRunsGoesOnWhenACutRoundStops(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 30\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(args ...string) (*exec.Cmd, chan struct{}) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		return cmd, done
	}
	agent, agentDone := start("-p")
	user, userDone := start("--resume", "s1")
	defer agent.Process.Kill()
	defer user.Process.Kill()
	execed(t, agent, user)
	if err := stopCutRound(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	select {
	case <-agentDone:
	case <-time.After(5 * time.Second):
		t.Error("the agent of the cut round still runs")
	}
	select {
	case <-userDone:
		t.Error("what the user's Claude Code ran was stopped, and so it ended")
	default:
	}
}

// A pause frees the memory of its computer: what the agent left apart in its worktree, a server and the containers of a
// Compose project, stops as the round is cut, and not as it goes on.
func TestAPauseStopsWhatTheRoundItCutLeftRunning(t *testing.T) {
	bin, seen := t.TempDir(), t.TempDir()
	server, downs := filepath.Join(seen, "server"), filepath.Join(seen, "downs")
	for name, script := range map[string]string{
		"claude": `#!/bin/sh
` + takePrompt("/dev/null") + `
echo '{"type":"system","subtype":"init","session_id":"s1"}'
pwd > '` + seen + `/dir'
setsid sh -c 'echo $$ > "` + server + `.new"; mv "` + server + `.new" "` + server + `"; exec sleep 60' < /dev/null > /dev/null 2>&1 &
while true; do sleep 0.05; done
`,
		"docker": `#!/bin/sh
case "$*" in
"compose ls "*) printf '[{"Name":"left","ConfigFiles":"%s/compose.yaml"},{"Name":"other","ConfigFiles":"/elsewhere/compose.yaml"}]' "$(cat '` + seen + `/dir')" ;;
*) echo "$*" >> '` + downs + `' ;;
esac
`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	fk := fake{bin: filepath.Join(bin, "claude"), state: seen}
	ctx, pause := context.WithCancelCause(context.Background())
	defer pause(nil)
	pid := 0
	go func() {
		for range 1000 {
			if raw, err := os.ReadFile(server); err == nil {
				pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		pause(ErrPaused)
	}()
	r, err := fk.factory(t, false).Run(ctx, Task{Source: source(t), Text: "Add work.txt"})
	if !errors.Is(context.Cause(ctx), ErrPaused) || err == nil || len(r.Rounds) != 1 || !r.Rounds[0].Cut || r.Rounds[0].Agent.SessionID != "s1" {
		t.Fatalf("paused: %+v, %v", r, err)
	}
	if pid == 0 {
		t.Fatal("the agent left no server")
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	if cwd, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "cwd")); err == nil {
		t.Errorf("the server the agent left still runs, in %s", cwd)
	}
	if got, _ := os.ReadFile(downs); string(got) != "compose -p left down --volumes --remove-orphans\n" {
		t.Errorf("docker was told %q", got)
	}
}

// execed waits until each command runs its own program: until then its process is a copy of the test's, which
// stopProcessesIn does not take for what the command is.
func execed(t *testing.T, cmds ...*exec.Cmd) {
	t.Helper()
	for _, cmd := range cmds {
		cmdline := filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid), "cmdline")
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if raw, err := os.ReadFile(cmdline); err != nil || strings.Contains(string(raw), cmd.Path) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not start", cmd.Path)
			}
		}
	}
}
