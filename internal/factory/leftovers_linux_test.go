//go:build linux

package factory

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/store"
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

// What a task leaves running out of its worktree, as a server that went to the root, keeps the task's temporary folder,
// which goes with another task once it ends; what works in the folder itself ends with the task.
func TestATemporaryFolderWaitsForWhatTheTaskLeftRunning(t *testing.T) {
	for name, c := range map[string]struct{ env, files string }{
		"by its environment":  {"env", "< /dev/null > /dev/null"},
		"by a file it writes": {"env -u TMPDIR", `< /dev/null > "$TMPDIR/server.log"`},
	} {
		t.Run(name, func(t *testing.T) { temporaryFolderWaits(t, c.env, c.files) })
	}
}

func temporaryFolderWaits(t *testing.T, env, files string) {
	src, fk := source(t), newFake(t)
	left, inside := filepath.Join(fk.state, "left"), filepath.Join(fk.state, "inside")
	run := func(dir, pid string) string {
		return `(cd "` + dir + `" && ` + env + ` setsid sh -c 'echo $$ > "` + pid + `"; exec sleep 60' ` + files + ` 2>&1 &)
while [ ! -s "` + pid + `" ]; do sleep 0.01; done
`
	}
	fk.set(t, "implementer", run("/", left)+run("$TMPDIR", inside)+"echo x > work.txt; git add work.txt; git commit --quiet -m work")
	f := fk.factory(t, false)
	pidOf := func(file string) int {
		raw, _ := os.ReadFile(file)
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		return pid
	}
	first, err := f.Run(t.Context(), Task{Source: src, Text: "Add work.txt"})
	if err != nil || !first.Done() {
		t.Fatalf("report = %+v, %v", first, err)
	}
	server := pidOf(left)
	t.Cleanup(func() { _ = syscall.Kill(server, syscall.SIGKILL) })
	if proc.Alive(pidOf(inside)) {
		t.Error("what worked in the task's temporary folder still runs")
	}
	dir := filepath.Join(f.Data, "tmp", first.ID)
	if !proc.Alive(server) {
		t.Fatal("what the task left running was stopped")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("its temporary folder went while it ran: %v", err)
	}
	if err := f.SweepTemp(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("its temporary folder went while it ran, as kamar started: %v", err)
	}
	_ = syscall.Kill(server, syscall.SIGKILL)
	for range 500 {
		if _, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(server), "cwd")); err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	fk.set(t, "implementer", "echo y > work.txt; git add work.txt; git commit --quiet -m work")
	if _, err := f.Run(t.Context(), Task{Source: src, Text: "Add work.txt"}); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(f.Data, "tmp", "*")); len(left) > 0 {
		t.Errorf("%q is still there once it ended", left)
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
"compose ls "*) [ ! -f '` + seen + `/dir' ] || left=$(printf '{"Name":"left","ConfigFiles":"%s/compose.yaml"},' "$(cat '` + seen + `/dir')")
	printf '[%s{"Name":"other","ConfigFiles":"/elsewhere/compose.yaml"}]' "$left" ;;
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

// dockerWith puts first in the PATH a docker whose Compose projects are the files of a folder, by name, each with its
// configuration files and, in a second line, its status, whose volumes are those of another, each named as its project,
// and that keeps what it is told to take down or stop.
func dockerWith(t *testing.T) (projects, volumes, downs string) {
	t.Helper()
	bin := t.TempDir()
	projects, volumes, downs = filepath.Join(bin, "projects"), filepath.Join(bin, "volumes"), filepath.Join(bin, "downs")
	script := `#!/bin/sh
case "$*" in
"compose ls "*) sep=; printf '['; for p in '` + projects + `'/*; do
	[ -f "$p" ] && printf '%s{"Name":"%s","ConfigFiles":"%s","Status":"%s"}' "$sep" "${p##*/}" "$(sed -n 1p "$p")" "$(sed -n 2p "$p")" && sep=,
done; echo ']' ;;
"volume ls "*) [ ! -f '` + bin + `/down' ] || exit 1; ls '` + volumes + `' ;;
"network ls "*) ;;
"compose -p "*) name=$3; shift 2; echo "$*" >> '` + downs + `'; case "$*" in
	*" stop") files=$(sed -n 1p '` + projects + `/'"$name"); printf '%s\nexited(1)' "$files" > '` + projects + `/'"$name" ;;
	*) rm -f '` + projects + `/'"$name" ;;
	esac
	case "$*" in *" --volumes "*) rm -f '` + volumes + `/'"$name" ;; esac ;;
*) exit 1 ;;
esac
`
	if err := errors.Join(os.Mkdir(projects, 0o755), os.Mkdir(volumes, 0o755), os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return projects, volumes, downs
}

// A compose file may fix its project's name: started from a worktree, it takes the project another folder had running, or
// the data of one that is down, and Docker says it is the worktree's. The user may have started it once the worktree
// was there, as between two rounds of a task.
func TestAComposeProjectThatWasThereBeforeARunStaysWithItsData(t *testing.T) {
	projects, volumes, downs := dockerWith(t)
	put := func(folder, name, says string) {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(says), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fk := newFake(t)
	f := fk.factory(t, false)
	starts := func(names string) string {
		return `for p in ` + names + `; do echo "$PWD/compose.yaml" > '` + projects + `/'"$p"; done`
	}
	const commits = "\necho more >> work.txt; git add work.txt; git commit --quiet -m work"
	fk.set(t, "implementer", starts("first")+commits)
	task := Task{Source: source(t), Text: "Add work.txt", Setup: starts("setup")}
	r, err := f.Run(t.Context(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	told := func(when string, want ...string) {
		t.Helper()
		raw, _ := os.ReadFile(downs)
		os.Remove(downs)
		got := strings.Split(strings.TrimSpace(string(raw)), "\n")
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s, docker was told %q, want %q", when, got, want)
		}
	}
	const down = " down --volumes --remove-orphans"
	told("of what the setup and the agent started", "first"+down, "setup"+down)

	// Now that the worktree is there, the user starts one, and has three that do not run: two with their containers, of
	// which the agent makes anew all or a part, and one with no more than its data.
	const user = "/home/user/app/compose.yaml"
	put(projects, "running", user+"\nexited(1), running(1)")
	put(projects, "stopped", user+"\nexited(2)")
	put(projects, "part", user+"\nexited(2)")
	put(volumes, "data", "")
	again := starts("running stopped data mine "+r.ID) + `; echo "` + user + `,$PWD/compose.yaml" > '` + projects + `/part'`
	fk.set(t, "implementer", again+commits)
	// Its gates start them all again.
	task.Gates = []gates.Gate{{Name: "app", Command: again}}
	task.Prior, task.Reply = &r, "Add more"
	if r, err = f.Run(t.Context(), task); err != nil || len(r.Rounds) != 2 {
		t.Fatalf("going on, the report = %+v, %v", r, err)
	}
	told("after a round", slices.Repeat([]string{"data down --remove-orphans", "mine" + down, r.ID + down, "part stop", "stopped stop"}, 2)...)

	// The user starts two of them again, with the containers made from the worktree, and the next round is cut.
	put(projects, "part", user+","+r.Worktree.Dir+"/compose.yaml\nrunning(2)")
	put(projects, "stopped", r.Worktree.Dir+"/compose.yaml\nrunning(1)")
	noteCompose(t.Context(), r.Worktree.Dir)
	cmd := exec.Command("sh", "-c", again)
	cmd.Dir = r.Worktree.Dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := stopCutRound(t.Context(), r.Worktree.Dir); err != nil {
		t.Fatal(err)
	}
	told("after a cut", "data down --remove-orphans", "mine"+down, r.ID+down)
	if _, err := os.Stat(filepath.Join(volumes, "data")); err != nil {
		t.Errorf("the user's data went: %v", err)
	}
}

// A pause leaves the user's project as it was: when they start it again with the containers made from the worktree, the
// round that goes on leaves it on, and what its agent starts then is told from it still.
func TestAComposeProjectItsUserStartsDuringAPauseGoesOn(t *testing.T) {
	projects, _, downs := dockerWith(t)
	part := filepath.Join(projects, "part")
	const user = "/home/user/app/compose.yaml"
	put := func(says string) {
		if err := os.WriteFile(part, []byte(says), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(user + "\nexited(2)")
	fk := newFake(t)
	takes := `echo "` + user + `,$PWD/compose.yaml" > '` + part + `.new'; mv '` + part + `.new' '` + part + `'`
	fk.set(t, "implementer", `echo '{"type":"system","subtype":"init","session_id":"impl-1"}'; `+takes+"; while true; do sleep 0.05; done")
	f, task := fk.factory(t, false), Task{Source: source(t), Text: "Add work.txt"}
	ctx, pause := context.WithCancelCause(t.Context())
	defer pause(nil)
	go func() {
		for ctx.Err() == nil {
			if raw, _ := os.ReadFile(part); strings.Contains(string(raw), user+",") {
				pause(ErrPaused)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	r, err := f.Run(ctx, task)
	if !errors.Is(context.Cause(ctx), ErrPaused) || err == nil || len(r.Rounds) != 1 || !r.Rounds[0].Cut {
		t.Fatalf("paused: %+v, %v", r, err)
	}
	if got, _ := os.ReadFile(downs); string(got) != "part stop\n" {
		t.Errorf("as it was paused, docker was told %q", got)
	}

	os.Remove(downs)
	put(user + "," + r.Worktree.Dir + "/compose.yaml\nrunning(2)")
	fk.set(t, "implementer", takes+"; echo \"$PWD/compose.yaml\" > '"+projects+"/mine'; echo more >> work.txt; git add work.txt; git commit --quiet -m work")
	task.Prior, task.Reply = &r, store.ComputerBack
	if r, err = f.Run(t.Context(), task); err != nil || !r.Done() {
		t.Fatalf("going on, it is not done: %v", err)
	}
	if got, _ := os.ReadFile(downs); string(got) != "mine down --volumes --remove-orphans\n" {
		t.Errorf("as it went on, docker was told %q, want only what the agent started anew down", got)
	}
}

// The user may start from their folder, while a round runs, the project its agent started first: Compose keeps the
// containers that do not differ, such as the database's, and the project is theirs from then on, with its data.
func TestAComposeProjectItsUserJoinsDuringARoundStaysWithItsData(t *testing.T) {
	projects, volumes, downs := dockerWith(t)
	app := filepath.Join(projects, "app")
	fk := newFake(t)
	fk.set(t, "implementer", `echo "$PWD/compose.yaml" > '`+projects+`/mine'; echo "$PWD/compose.yaml" > '`+app+`'; touch '`+volumes+`/app'
echo "/home/user/app/compose.yaml,$PWD/compose.yaml" > '`+app+`'
echo more >> work.txt; git add work.txt; git commit --quiet -m work`)
	f, task := fk.factory(t, false), Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(t.Context(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// It goes on in a second round, once kamar left it.
	fk.set(t, "implementer", "echo more >> work.txt; git add work.txt; git commit --quiet -m work")
	task.Prior, task.Reply = &r, "Add more"
	if r, err = f.Run(t.Context(), task); err != nil || len(r.Rounds) != 2 {
		t.Fatalf("going on, the report = %+v, %v", r, err)
	}
	if got, _ := os.ReadFile(downs); string(got) != "mine down --volumes --remove-orphans\n" {
		t.Errorf("docker was told %q, want only what is the agent's alone down", got)
	}
	for _, path := range []string{app, filepath.Join(volumes, "app")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("the user's project lost something: %v", err)
		}
	}
}

// With a compose file that fixes its project's name, two tasks of a repository share the project: what each starts takes
// over all of the other's containers or a part of them. It goes on while one of them works, ends with the last, and what
// was there before them is as it was.
func TestAComposeProjectTwoTasksShareEndsWithTheLast(t *testing.T) {
	const gone, kept, stop = "app down --volumes --remove-orphans\n", "app down --remove-orphans\n", "app stop\n"
	const user = "/home/user/app/compose.yaml"
	for _, c := range []struct {
		name string
		// before is the user's project, as dockerWith has them, and data that its volume is there.
		before string
		data   bool
		// part says the second task takes over only a part of the first's containers.
		part bool
		// firstEnds says the first task ends before the second, and then what docker is told as one ends, and the other.
		firstEnds bool
		one, last string
	}{
		{name: "taken over whole", one: gone},
		{name: "taken over whole and the first ends first", firstEnds: true, last: gone},
		{name: "taken over in part", part: true, last: gone},
		{name: "taken over in part and the first ends first", part: true, firstEnds: true, last: gone},
		{name: "whole with the data of the user", data: true, one: kept},
		{name: "in part with the data of the user", data: true, part: true, last: kept},
		{name: "in part with the data of the user and the first ends first", data: true, part: true, firstEnds: true, last: kept},
		{name: "whole and stopped before", before: user + "\nexited(2)", one: stop},
		{name: "in part and stopped before", before: user + "\nexited(2)", part: true, last: stop},
		{name: "whole and running before", before: user + "\nrunning(2)"},
		{name: "in part and running before", before: user + "\nrunning(2)", part: true, firstEnds: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			projects, volumes, downs := dockerWith(t)
			app, trees := filepath.Join(projects, "app"), t.TempDir()
			put := func(path, says string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(says), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			a, b := filepath.Join(trees, "t1"), filepath.Join(trees, "t2")
			if err := errors.Join(os.MkdirAll(filepath.Join(a, ".git"), 0o755), os.MkdirAll(filepath.Join(b, ".git"), 0o755)); err != nil {
				t.Fatal(err)
			}
			if c.before != "" {
				put(app, c.before)
			}
			if c.data {
				put(filepath.Join(volumes, "app"), "")
			}
			noteCompose(t.Context(), a)
			put(app, a+"/compose.yaml\nrunning(2)")
			noteCompose(t.Context(), b)
			if c.part {
				put(app, a+"/compose.yaml,"+b+"/compose.yaml\nrunning(2)")
			} else {
				put(app, b+"/compose.yaml\nrunning(2)")
			}
			ends := []string{b, a}
			if c.firstEnds {
				ends = []string{a, b}
			}
			for i, want := range []string{c.one, c.last} {
				stopLeftovers(t.Context(), ends[i])
				if got, _ := os.ReadFile(downs); string(got) != want {
					t.Errorf("as %s ends, docker was told %q, want %q", filepath.Base(ends[i]), got, want)
				}
				os.Remove(downs)
			}
			if _, err := os.Stat(filepath.Join(volumes, "app")); c.data && err != nil {
				t.Errorf("the user's data went: %v", err)
			}
		})
	}
}

// When Docker did not answer before a run, only what has the name of the worktree is known to be its own.
func TestWhatKamarCannotTellOfAComposeProjectStays(t *testing.T) {
	projects, _, downs := dockerWith(t)
	broken := filepath.Join(filepath.Dir(projects), "down")
	dir := filepath.Join(t.TempDir(), "w1")
	if err := errors.Join(os.MkdirAll(filepath.Join(dir, ".git"), 0o755), os.WriteFile(broken, nil, 0o644)); err != nil {
		t.Fatal(err)
	}
	noteCompose(t.Context(), dir)
	os.Remove(broken)
	noteCompose(t.Context(), dir)
	for _, name := range []string{"w1", "app"} {
		if err := os.WriteFile(filepath.Join(projects, name), []byte(dir+"/compose.yaml"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stopLeftovers(t.Context(), dir)
	if got, _ := os.ReadFile(downs); string(got) != "w1 down --volumes --remove-orphans\n" {
		t.Errorf("docker took down %q", got)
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
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	noteCompose(t.Context(), dir)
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
