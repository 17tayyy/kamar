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

// TestACutReviewLeavesNoCopyNorReviewer has kamar die during a review: its reviewer and the copy it worked in are left,
// and both go when the task goes on, when it is cleaned up and when kamar starts again, but not those of another task.
func TestACutReviewLeavesNoCopyNorReviewer(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, true)
	first, err := f.Run(t.Context(), Task{Source: src, Text: "Add work.txt"})
	if err != nil || !first.Done() {
		t.Fatalf("report = %+v, %v", first, err)
	}
	head, err := first.Worktree.Head(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nwhile true; do sleep 0.05; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ended := exec.Command("true")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	cutReview := func(id string, n, pid int) (string, chan struct{}) {
		cp, _, err := f.reviewCopy(t.Context(), Task{Source: src}, id, n, first.Worktree, head)
		if err != nil {
			t.Fatal(err)
		}
		at := strings.TrimSuffix(cp.Dir, strconv.Itoa(os.Getpid())) + strconv.Itoa(pid)
		if at != cp.Dir {
			if err := os.Rename(cp.Dir, at); err != nil {
				t.Fatal(err)
			}
			cp.Dir = at
		}
		cmd := exec.Command(bin, "-p", "--output-format", "stream-json")
		cmd.Dir = cp.Dir
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		t.Cleanup(func() { cmd.Process.Kill() })
		execed(t, cmd)
		return cp.Dir, done
	}
	gone := func(when, dir string, done chan struct{}) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("%s, the reviewer of the cut review still runs", when)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s, the copy %s of the cut review is still there: %v", when, dir, err)
		}
	}
	otherDir, otherDone := cutReview(first.ID+"-1", 2, os.Getpid())
	dir, done := cutReview(first.ID, 2, ended.Process.Pid)
	prior := first
	if _, err := f.Run(t.Context(), Task{ID: first.ID, Source: src, Text: "Add work.txt", Prior: &prior, Reply: "Go on"}); err != nil {
		t.Fatal(err)
	}
	gone("once the task goes on", dir, done)
	dir, done = cutReview(first.ID, 7, os.Getpid())
	if err := f.Cleanup(t.Context(), src, first.ID); err != nil {
		t.Fatal(err)
	}
	gone("once the task is cleaned up", dir, done)
	dir, done = cutReview(first.ID, 1, ended.Process.Pid)
	if err := f.SweepReviews(t.Context()); err != nil {
		t.Fatal(err)
	}
	gone("once kamar starts again", dir, done)
	select {
	case <-otherDone:
		t.Error("the reviewer of another task was stopped")
	default:
	}
	if _, err := os.Stat(otherDir); err != nil {
		t.Errorf("the copy of another task's review is gone: %v", err)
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
"volume ls "*|"network ls "*) ;;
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

// worktreeSince leaves at dir what git makes of a worktree, as made at a time.
func worktreeSince(t *testing.T, dir string, at time.Time) {
	t.Helper()
	git := filepath.Join(dir, ".git")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(git, []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(git, at, at); err != nil {
		t.Fatal(err)
	}
}

// A compose file may fix its project's name: started from a worktree, it takes the project another folder had running,
// and Docker says it is the worktree's. Its data is not.
func TestAComposeProjectThatWasThereBeforeTheWorktreeStaysWithItsData(t *testing.T) {
	bin, dir := t.TempDir(), filepath.Join(t.TempDir(), "w1")
	made := time.Date(2026, 3, 4, 10, 0, 0, 5e8, time.UTC)
	worktreeSince(t, dir, made)
	downs, volume, network := filepath.Join(bin, "downs"), filepath.Join(bin, "volume"), filepath.Join(bin, "network")
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
case "$*" in
"compose ls "*) printf '[{"Name":"app","ConfigFiles":"%s/compose.yaml"}]' '`+dir+`' ;;
"volume ls --quiet --filter label=com.docker.compose.project=app") if [ -s '`+volume+`' ]; then echo app_db; fi ;;
"network ls --quiet --filter label=com.docker.compose.project=app") if [ -s '`+network+`' ]; then echo 0a1b; fi ;;
"volume inspect --format {{json .CreatedAt}} app_db") cat '`+volume+`' ;;
"network inspect --format {{json .Created}} 0a1b") cat '`+network+`' ;;
"compose -p "*) echo "$*" >> '`+downs+`' ;;
*) exit 1 ;;
esac
`), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	const before, after = `"2026-03-04T10:59:59+01:00"`, `"2026-03-04T11:00:00+01:00"`
	for _, c := range []struct {
		name, volume, network string
		goes                  bool
	}{
		{"all of it since", after, `"2026-03-04T10:00:00.7Z"`, true},
		{"neither volumes nor networks", "", "", true},
		{"a volume from before", before, `"2026-03-04T10:00:00.7Z"`, false},
		{"a network from before", "", `"2026-03-04T09:00:00.123456789Z"`, false},
		{"a volume of who knows when", "n/a", "", false},
	} {
		os.Remove(downs)
		for path, says := range map[string]string{volume: c.volume, network: c.network} {
			if err := os.WriteFile(path, []byte(says), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		stopLeftovers(t.Context(), dir)
		if got, _ := os.ReadFile(downs); (string(got) == "compose -p app down --volumes --remove-orphans\n") != c.goes || !c.goes && len(got) > 0 {
			t.Errorf("%s: docker was told %q", c.name, got)
		}
	}
}

// What the subagents of an agent started goes with what it started itself, and what another folder has stays.
func TestTheComposeProjectsOfAWorktreeAndOfItsSubagentsEndTogether(t *testing.T) {
	bin, dir := t.TempDir(), filepath.Join(t.TempDir(), "w1")
	downs := filepath.Join(bin, "downs")
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
case "$*" in
"compose ls "*) printf '[{"Name":"own","ConfigFiles":"%s/compose.yaml"},{"Name":"part","ConfigFiles":"%s.agents/agent-1/compose.yaml"},{"Name":"other","ConfigFiles":"%s0/compose.yaml"}]' '`+dir+`' '`+dir+`' '`+dir+`' ;;
"volume ls "*|"network ls "*) ;;
*) echo "$*" >> '`+downs+`' ;;
esac
`), 0o755); err != nil {
		t.Fatal(err)
	}
	worktreeSince(t, dir, time.Now())
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	const want = "compose -p own down --volumes --remove-orphans\ncompose -p part down --volumes --remove-orphans\n"
	stopLeftovers(t.Context(), dir)
	if got, _ := os.ReadFile(downs); string(got) != want {
		t.Errorf("as a round ends, docker was told %q", got)
	}
	os.Remove(downs)
	if err := stopCutRound(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(downs); string(got) != want {
		t.Errorf("as a cut one does, docker was told %q", got)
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
