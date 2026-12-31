package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// The user pauses the desk with a task at work, stopping it: its agent stops, nothing starts there though kamar worker
// is started again, while the laptop takes the task any computer may run, and once resumed the task goes on in its session and its worktree, and ends, with nobody asked.
func TestATaskItsPausedComputerStoppedGoesOnInItsSession(t *testing.T) {
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	s.Tools = &mcp.Server{Store: st, Config: s.Config}
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	seen := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
case " $* " in
*" --resume s-paused "*)
	pwd > '`+seen+`/dir'
	echo '{"type":"system","subtype":"init","session_id":"s-paused"}'
	echo second > second.txt
	echo '{"type":"result","subtype":"success","is_error":false,"result":"Went on.","session_id":"s-paused","num_turns":1}'
	exit 0;;
esac
echo first > first.txt
git add first.txt && git commit --quiet -m "First half"
echo '{"type":"system","subtype":"init","session_id":"s-paused"}'
while true; do sleep 0.05; done
`)
	task, _ := st.Add(store.Task{Source: src, Text: "Make two files", Machine: "desk"})
	data := t.TempDir()
	start := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- deskWorker(url, token, data, bin).Run(ctx) }()
		return func() { cancel(); <-done }
	}
	stop := start()
	waitState(t, st, task.ID, func(t store.Task) bool {
		return t.State == store.Running && strings.Contains(string(t.Report), `"SessionID":"s-paused"`)
	})
	client := Client{Server: url, Token: token}
	note, err := client.PauseMachine(context.Background(), "desk", true, time.Now().Add(time.Hour))
	if err != nil || !strings.Contains(note, "the task it runs stops now") {
		t.Fatalf("PauseMachine = %q, %v", note, err)
	}
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Running })
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.Queued || got.Machine != "desk" || got.Reply != store.PausedBack || len(r.Rounds) != 1 || !r.Rounds[0].Cut {
		t.Fatalf("paused, the task is %s on %q, told %q: %s, with %s", got.State, got.Machine, got.Reply, got.Error, got.Report)
	}
	if !strings.HasPrefix(store.PausedBack, factory.PausedBack) {
		t.Error("the factory does not know kamar's reply for a computer that is resumed")
	}
	if !errors.Is(queue.ErrPaused, factory.ErrPaused) {
		t.Error("the factory does not know the pause that ends a run, to stop what it left running")
	}
	stop()
	stop = start()
	defer func() { stop() }()
	// First of the order, the desk would take it.
	if err := st.SetMachineOrder([]string{"desk", "laptop"}); err != nil {
		t.Fatal(err)
	}
	_, other, err := st.AddDevice("laptop")
	if err != nil {
		t.Fatal(err)
	}
	quick := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, quick, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
echo done > done.txt
echo '{"type":"system","subtype":"init","session_id":"s-other"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Made it.","session_id":"s-other","num_turns":1}'
`)
	laptop := deskWorker(url, other, t.TempDir(), quick)
	laptop.Machine = "laptop"
	lctx, lstop := context.WithCancel(context.Background())
	ldone := make(chan error, 1)
	go func() { ldone <- laptop.Run(lctx) }()
	defer func() { lstop(); <-ldone }()
	anyone, _ := st.Add(store.Task{Source: src, Text: "Make another file", Machine: store.AnyMachine})
	if got := waitState(t, st, anyone.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running }); got.State != store.Done || got.Machine != "laptop" {
		t.Errorf("with the desk paused, the task of any computer is %s on %q: %s", got.State, got.Machine, got.Error)
	}
	if got, _ := st.Get(task.ID); got.State != store.Queued {
		t.Fatalf("paused, and its kamar worker started again, the task is %s", got.State)
	}
	if note, err := client.ResumeMachine(context.Background(), "desk"); err != nil || note != "desk takes tasks again" {
		t.Fatalf("ResumeMachine = %q, %v", note, err)
	}
	got = waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	r = factory.Report{}
	json.Unmarshal(got.Report, &r)
	dir, _ := os.ReadFile(filepath.Join(seen, "dir"))
	if got.State != store.Done || len(r.Rounds) != 2 || r.Rounds[1].Told != store.PausedBack || len(r.Commits) != 2 || strings.TrimSpace(string(dir)) != r.Worktree.Dir {
		t.Errorf("resumed, the task went on to %s, %s, in %q: %s", got.State, got.Error, dir, got.Report)
	}
}

// Paused before its agent left a session, a task starts there again with a new one.
func TestATaskPausedBeforeItsAgentLeftASessionStartsAgain(t *testing.T) {
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	s.Tools = &mcp.Server{Store: st, Config: s.Config}
	src, seen := t.TempDir(), t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
if [ ! -f '`+seen+`/started' ]; then
	touch '`+seen+`/started'
	while true; do sleep 0.05; done
fi
echo done > done.txt
echo '{"type":"system","subtype":"init","session_id":"s-new"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Made it.","session_id":"s-new","num_turns":1}'
`)
	task, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk"})
	w := deskWorker(url, token, t.TempDir(), bin)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	waitState(t, st, task.ID, func(store.Task) bool { _, err := os.Stat(filepath.Join(seen, "started")); return err == nil })
	client := Client{Server: url, Token: token}
	if _, err := client.PauseMachine(ctx, "desk", true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Running }); got.State != store.Queued {
		t.Fatalf("paused, the task is %s: %s", got.State, got.Error)
	}
	if _, err := client.ResumeMachine(ctx, "desk"); err != nil {
		t.Fatal(err)
	}
	if got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running }); got.State != store.Done {
		t.Errorf("resumed, the task went on to %s, %s: %s", got.State, got.Error, got.Report)
	}
}

// Pausing the desk with its tasks stopped stops the check of a pull request it runs too, which it does again once
// resumed.
func TestThePauseOfAComputerStopsItsChecksToDoThemAgain(t *testing.T) {
	seen := t.TempDir()
	s, st, url, token, _, c := checkWorldOf(t, "echo run >> '"+seen+"/runs'; [ -f '"+seen+"/go' ] || sleep 60")
	s.Config = config.Fixed(config.Config{})
	s.Tools = &mcp.Server{Store: st, Config: s.Config}
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir()}}, Wait: 200 * time.Millisecond}
	run(t, w)
	runs := func() int {
		data, _ := os.ReadFile(filepath.Join(seen, "runs"))
		return strings.Count(string(data), "run")
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for range 400 {
			if ok() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("not in ten seconds: " + what)
	}
	until("the desk runs the check", func() bool { return runs() == 1 })
	if _, err := w.Client.PauseMachine(context.Background(), "desk", true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	places := func() store.Place {
		ps, err := st.Places(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return ps[0]
	}
	if p := places(); p.Name != "desk" || !p.Paused || p.On {
		t.Errorf("the desk's place is %+v", p)
	}
	// The desk stopped it and says no more of it, so it waits again; paused, the desk does not take it.
	quiet := func() {
		if _, err := st.DB().Exec(`UPDATE merge_checks SET seen = '2020-01-01T00:00:00Z' WHERE id = ? AND done = 0`, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	for range 30 {
		quiet()
		time.Sleep(50 * time.Millisecond)
	}
	if got, _, _ := st.MergeCheckOf(c.Task); got.Seen.Year() != 2020 || got.Done {
		t.Fatalf("paused, the desk still runs the check: %+v", got)
	}
	if n := runs(); n != 1 {
		t.Fatalf("paused, the desk ran the check %d times", n)
	}
	os.WriteFile(filepath.Join(seen, "go"), nil, 0o644)
	if _, err := w.Client.ResumeMachine(context.Background(), "desk"); err != nil {
		t.Fatal(err)
	}
	until("the desk does the check again", func() bool {
		got, _, _ := st.MergeCheckOf(c.Task)
		return got.Done && got.Failure == ""
	})
}
