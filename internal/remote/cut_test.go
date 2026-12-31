package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// deskWorker is the desk's worker for the tasks of the tests here, with its data in data and Claude Code at bin.
func deskWorker(url, token, data, bin string) *Worker {
	return &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: data, Runner: agent.Runner{Binary: bin, Grace: 200 * time.Millisecond},
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond, Wait: time.Second}
}

// TestDeskWorkerProcess is the desk's kamar worker in a process of its own, for a test to kill it, to stop it with
// SIGTERM as its computer does when it shuts down or restarts, or with SIGINT as a person does with Ctrl-C, which it
// hears as kamar worker does.
func TestDeskWorkerProcess(t *testing.T) {
	url := os.Getenv("KAMAR_TEST_DESK_SERVER")
	if url == "" {
		t.Skip("started by the tests of the tasks a computer cuts")
	}
	ctx, stop := Stopping(context.Background())
	defer stop()
	deskWorker(url, os.Getenv("KAMAR_TEST_DESK_TOKEN"), os.Getenv("KAMAR_TEST_DESK_DATA"), os.Getenv("KAMAR_TEST_DESK_CLAUDE")).
		Run(ctx)
}

// A task cut on the desk goes on there by itself once it is back, as another process of kamar worker: whether the
// desk stopped answering, as when kamar worker is killed or the computer loses its power, or kamar worker was stopped
// with SIGTERM, as when the computer restarts or the cloud takes the machine back. Not when a person stops kamar worker
// and its tasks with Ctrl-C, or the desktop app's Cancel them and stop: the task ends cancelled, as they said.
func TestATaskCutOnAComputerGoesOnThereByItself(t *testing.T) {
	for _, how := range []string{"killed", "restarted", "interrupted"} {
		t.Run(how, func(t *testing.T) { cutAndGoOn(t, how) })
	}
}

func cutAndGoOn(t *testing.T, how string) {
	if _, err := os.Stat("/proc/self/cwd"); err != nil {
		t.Skip("kamar finds what a cut round left running through /proc")
	}
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")

	// Its first run commits, starts its session and works on until it is killed, even once its worker is gone; going
	// on in that session, it says whether the first is still alive, where it runs and with what.
	seen := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
case " $* " in
*" --resume s-cut "*)
	kill -0 "$(cat '`+seen+`/first')" 2>/dev/null && echo alive > '`+seen+`/first-alive'
	pwd > '`+seen+`/dir'
	echo "$*" > '`+seen+`/args'
	echo '{"type":"system","subtype":"init","session_id":"s-cut"}'
	echo second > second.txt
	echo '{"type":"result","subtype":"success","is_error":false,"result":"Went on.","session_id":"s-cut","num_turns":1}'
	exit 0;;
esac
echo $$ > '`+seen+`/first'
echo first > first.txt
git add first.txt && git commit --quiet -m "First half"
echo '{"type":"system","subtype":"init","session_id":"s-cut"}'
while true; do sleep 0.05; done
`)
	t.Cleanup(func() {
		if raw, err := os.ReadFile(filepath.Join(seen, "first")); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
				syscall.Kill(-pid, syscall.SIGKILL)
				syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	task, _ := st.Add(store.Task{Source: src, Text: "Make two files", Machine: "desk"})
	data := t.TempDir()

	desk := exec.Command(os.Args[0], "-test.run=^TestDeskWorkerProcess$")
	desk.Env = append(os.Environ(), "KAMAR_TEST_DESK_SERVER="+url, "KAMAR_TEST_DESK_TOKEN="+token,
		"KAMAR_TEST_DESK_DATA="+data, "KAMAR_TEST_DESK_CLAUDE="+bin)
	if err := desk.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { desk.Process.Kill(); desk.Wait() })
	running := waitState(t, st, task.ID, func(t store.Task) bool {
		return t.State == store.Running && strings.Contains(string(t.Report), `"SessionID":"s-cut"`)
	})
	if !strings.Contains(string(running.Report), `"SessionID":"s-cut"`) {
		t.Fatalf("the server never heard of the session of the running task: %s %s", running.State, running.Report)
	}
	switch how {
	case "interrupted":
		desk.Process.Signal(os.Interrupt)
		desk.Wait()
		got, _ := st.Get(task.ID)
		if got.State != store.Cancelled || !strings.Contains(got.Error, "stopped by hand on desk") || got.Reply != "" {
			t.Fatalf("the task a person stopped with its worker is %s, %q, told %q", got.State, got.Error, got.Reply)
		}
		// A person stopped it, from kamar on the desk, not kamar on its own.
		if got.Stopped == nil || got.Stopped.By != store.StopByCLI || got.Stopped.Machine != "desk" {
			t.Errorf("the task a person stopped with its worker was stopped by %+v", got.Stopped)
		}
		if replies, _ := st.RepliesOf(task.ID); len(replies) != 0 {
			t.Errorf("kamar had it go on: %+v", replies)
		}
		return
	case "killed":
		desk.Process.Kill()
		desk.Wait()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if n, _ := st.Lapse(0); n > 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	default:
		// It goes back to the queue as kamar worker stops, without waiting for the desk to stop answering.
		desk.Process.Signal(syscall.SIGTERM)
		desk.Wait()
	}
	lapsed, _ := st.Get(task.ID)
	var r factory.Report
	json.Unmarshal(lapsed.Report, &r)
	if lapsed.State != store.Queued || lapsed.Machine != "desk" || lapsed.Reply != store.ComputerBack || r.Worktree.Dir == "" ||
		len(r.Rounds) != 1 || !r.Rounds[0].Cut || r.Rounds[0].Agent.SessionID != "s-cut" {
		t.Fatalf("the lapsed task is %s on %q with %s", lapsed.State, lapsed.Machine, lapsed.Report)
	}
	if !strings.HasPrefix(store.ComputerBack, factory.ComputerBack) {
		t.Error("the factory does not know kamar's reply for a computer that answers again")
	}
	if replies, _ := st.RepliesOf(task.ID); len(replies) != 1 || replies[0].By != store.ByKamar {
		t.Errorf("kamar's going on was kept as %+v", replies)
	}
	tools := &mcp.Server{Store: st, Config: s.Config}
	if raw, err := tools.Call(context.Background(), "get_task", json.RawMessage(`{"id":"`+task.ID+`","short":true}`)); err != nil || raw == nil ||
		!strings.Contains(mustJSON(raw), "stopped answering: it goes on in its session once that computer answers again") {
		t.Errorf("the queued task reads %s, %v", raw, err)
	}
	w := deskWorker(url, token, data, bin)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	cancel()
	<-done
	if got.State != store.Done {
		t.Fatalf("the task went on to %s: %s", got.State, got.Error)
	}
	args, _ := os.ReadFile(filepath.Join(seen, "args"))
	dir, _ := os.ReadFile(filepath.Join(seen, "dir"))
	if !strings.Contains(string(args), "--resume s-cut") || strings.TrimSpace(string(dir)) != r.Worktree.Dir {
		t.Errorf("its agent went on with %q in %q, not in %s", args, dir, r.Worktree.Dir)
	}
	if _, err := os.Stat(filepath.Join(seen, "first-alive")); err == nil {
		t.Error("the agent of the cut round still ran in the worktree when the task went on")
	}
	json.Unmarshal(got.Report, &r)
	if len(r.Rounds) != 2 || !r.Rounds[0].Cut || r.Rounds[1].Cut || r.Rounds[1].Told != store.ComputerBack || len(r.Commits) != 2 {
		t.Errorf("the report once it went on: %s", got.Report)
	}
}

// A new task whose kamar worker is stopped with SIGTERM as it sets its worktree up, before its agent starts, starts anew
// on that computer once it is back, in a new worktree, and ends as any other; stopped so again as it starts anew, it
// waits for a person.
func TestATaskCutAsItsWorktreeIsSetUpStartsAnewOnThatComputerOnce(t *testing.T) {
	s, st, url, token := server(t)
	src, seen, data := t.TempDir(), t.TempDir(), t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	// The setup leaves something halfway and hangs while hang is there; it says whether it found what another left.
	hang := filepath.Join(seen, "hang")
	setup := `[ -f half.txt ] && touch '` + seen + `/kept'; echo half > half.txt; echo run >> '` + seen + `/setups'; ` +
		`while [ -f '` + hang + `' ]; do sleep 0.05; done; rm half.txt`
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Setup: setup, Ready: new(false)}}})
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
echo '{"type":"system","subtype":"init","session_id":"s-new"}'
echo work > work.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Worked.","session_id":"s-new","num_turns":1}'
`)
	setups := func() int {
		raw, _ := os.ReadFile(filepath.Join(seen, "setups"))
		return strings.Count(string(raw), "run")
	}
	// stopped has the desk's kamar worker run task id until its setup hangs, and stops it as its computer does.
	stopped := func(id string) store.Task {
		t.Helper()
		if err := os.WriteFile(hang, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		before := setups()
		desk := exec.Command(os.Args[0], "-test.run=^TestDeskWorkerProcess$")
		desk.Env = append(os.Environ(), "KAMAR_TEST_DESK_SERVER="+url, "KAMAR_TEST_DESK_TOKEN="+token,
			"KAMAR_TEST_DESK_DATA="+data, "KAMAR_TEST_DESK_CLAUDE="+bin)
		if err := desk.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { desk.Process.Kill(); desk.Wait() }()
		waitState(t, st, id, func(store.Task) bool { return setups() > before })
		if setups() == before {
			t.Fatal("the setup of the task did not start")
		}
		desk.Process.Signal(syscall.SIGTERM)
		desk.Wait()
		got, _ := st.Get(id)
		return got
	}
	anew := func(id string) {
		t.Helper()
		got := stopped(id)
		if got.State != store.Queued || got.Machine != "desk" || len(got.Report) != 0 || got.Reply != "" || got.Error != "" {
			t.Fatalf("stopped as its worktree was set up, the task is %s on %q, told %q, %q: %s", got.State, got.Machine, got.Reply, got.Error, got.Report)
		}
		if replies, _ := st.RepliesOf(id); len(replies) != 1 || replies[0].By != store.ByKamar || replies[0].After != store.Running {
			t.Errorf("kamar's starting it anew was kept as %+v", replies)
		}
	}

	task, _ := st.Add(store.Task{Source: src, Text: "Make work.txt", Machine: "desk"})
	anew(task.ID)
	if err := os.Remove(hang); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- deskWorker(url, token, data, bin).Run(ctx) }()
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	cancel()
	<-done
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.Done || len(r.Rounds) != 1 || r.Rounds[0].Told != "" || len(r.Commits) != 1 {
		t.Fatalf("started anew, it ended %s, %q: %s", got.State, got.Error, got.Report)
	}
	if _, err := os.Stat(filepath.Join(seen, "kept")); err == nil {
		t.Error("it started anew in the worktree of the run that was cut")
	}

	again, _ := st.Add(store.Task{Source: src, Text: "Make more.txt", Machine: "desk"})
	anew(again.ID)
	if got := stopped(again.ID); got.State != store.NeedsHuman || got.Error != reason.WorkerStopped.Text("name", "desk") ||
		!strings.Contains(string(got.Report), `"do":"look"`) || strings.Contains(string(got.Report), `"do":"go_on"`) {
		t.Errorf("stopped again before its agent started, it is %s, %q: %s", got.State, got.Error, got.Report)
	}
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// A run kamar took back from its computer, as when that computer stopped answering before its agent started, ends
// cancelled once the computer answers again and kamar tells it to stop: that does not undo what kamar made of the
// task, which still waits for a person with its decision, and the tasks after it stay as they were.
func TestALateRunOfATaskKamarTookBackLeavesItsDecision(t *testing.T) {
	_, st, url, token := server(t)
	ctx := context.Background()
	client := Client{Server: url, Token: token}
	task, _ := st.Add(store.Task{Source: "/src/acme", Text: "Make it", Machine: "desk"})
	after, _ := st.Add(store.Task{Source: "/src/acme", Text: "Then this", After: []string{task.ID}, Start: store.Auto})
	startAnew(t, st, client, task.ID)
	if got, err := client.Claim(ctx, Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 1 {
		t.Fatalf("claiming the task: %v %+v", err, got)
	}
	rec := Recorder{Client: client}
	report := json.RawMessage(`{"Worktree":{"Dir":"/work/acme","Branch":"kamar/make-it"}}`)
	if err := rec.Progress(task.ID, report); err != nil {
		t.Fatal(err)
	}
	// Its computer stops answering; kamar keeps leases to the second, so it looks a second ahead.
	if n, err := st.Lapse(-time.Second); err != nil || n != 1 {
		t.Fatalf("lapsing the task = %d, %v", n, err)
	}
	waiting, _ := st.Get(task.ID)
	if waiting.State != store.NeedsHuman || !strings.Contains(string(waiting.Report), `"Decision"`) {
		t.Fatalf("the lapsed task is %s with %s", waiting.State, waiting.Report)
	}
	got, err := client.Claim(ctx, Ask{Machine: "desk", Slots: 1, Running: []string{task.ID}})
	if err != nil || !slices.Contains(got.Stop, task.ID) {
		t.Fatalf("the computer back was not told to stop the run: %v %+v", err, got)
	}
	if err := rec.Finish(task.ID, store.Cancelled, report, queue.ErrStopped.Error()); err != nil {
		t.Fatal(err)
	}
	now, _ := st.Get(task.ID)
	if now.State != store.NeedsHuman || now.Error != waiting.Error || string(now.Report) != string(waiting.Report) {
		t.Errorf("the run stopped late left the task %s, %q, with %s", now.State, now.Error, now.Report)
	}
	if next, _ := st.Get(after.ID); next.Start != store.Auto {
		t.Errorf("the task after it starts %q", next.Start)
	}
}

// How a run its computer ended after kamar took its task back counts only while the task is as kamar left it, and only
// when it says something kamar does not know: never over what a person did with the task meanwhile.
func TestALateRunEndsItsTaskOnlyAsKamarLeftIt(t *testing.T) {
	report := json.RawMessage(`{"Worktree":{"Dir":"/work/acme","Branch":"kamar/make-it"}}`)
	done := json.RawMessage(`{"Worktree":{"Dir":"/work/acme","Branch":"kamar/make-it"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`)
	person := store.Stop{By: store.StopByUser, Name: "phone"}
	for _, tc := range []struct {
		name string
		// meanwhile is what happens to the task while its computer is quiet, kamar's lapse included.
		meanwhile func(t *testing.T, st *store.Store, id string)
		state     store.State
		failure   string
		want      store.State
		by        string
	}{
		{"a person cancelled it, then its computer went quiet", func(t *testing.T, st *store.Store, id string) {
			if _, err := st.Cancel(id, person); err != nil {
				t.Fatal(err)
			}
			lapse(t, st)
		}, store.Cancelled, queue.ErrStopped.Error(), store.Cancelled, store.StopByUser},
		{"a person cancelled it in the decision it waits on", func(t *testing.T, st *store.Store, id string) {
			lapse(t, st)
			if err := st.Drop(id, person); err != nil {
				t.Fatal(err)
			}
		}, store.Done, "", store.Cancelled, store.StopByUser},
		{"a person had it go on", func(t *testing.T, st *store.Store, id string) {
			lapse(t, st)
			if err := st.Answer(id, "Go on"); err != nil {
				t.Fatal(err)
			}
		}, store.Done, "", store.Queued, ""},
		{"nobody did anything, and the run went on to the end", func(t *testing.T, st *store.Store, id string) { lapse(t, st) },
			store.Done, "", store.Done, ""},
		{"a person stopped kamar worker by hand", func(t *testing.T, st *store.Store, id string) { lapse(t, st) },
			store.Cancelled, reason.WorkerStoppedByHand.Text("name", "desk"), store.Cancelled, store.StopByCLI},
		{"its computer stopped kamar worker", func(t *testing.T, st *store.Store, id string) { lapse(t, st) },
			store.Cancelled, reason.WorkerStopped.Text("name", "desk"), store.NeedsHuman, store.StopByKamar},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, st, url, token := server(t)
			client := Client{Server: url, Token: token}
			task, _ := st.Add(store.Task{Source: "/src/acme", Text: "Make it", Machine: "desk", WantsPR: true})
			startAnew(t, st, client, task.ID)
			if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 1 {
				t.Fatalf("claiming the task: %v %+v", err, got)
			}
			rec := Recorder{Client: client}
			if err := rec.Progress(task.ID, report); err != nil {
				t.Fatal(err)
			}
			tc.meanwhile(t, st, task.ID)
			// The computer is told when how the run ended was not kept, for it not to publish what the run did.
			if err := rec.Finish(task.ID, tc.state, done, tc.failure); errors.Is(err, queue.ErrNotKept) != (tc.state == store.Done && tc.want != store.Done) ||
				err != nil && !errors.Is(err, queue.ErrNotKept) {
				t.Fatalf("ending %s: %v", tc.state, err)
			}
			got, _ := st.Get(task.ID)
			by := ""
			if got.Stopped != nil {
				by = got.Stopped.By
			}
			if got.State != tc.want || by != tc.by {
				t.Errorf("the task is %s, stopped by %q, %q", got.State, by, got.Error)
			}
			if got.Publishing != (tc.want == store.Done) {
				t.Errorf("publishing it: %v", got.Publishing)
			}
		})
	}
}

// A run that went on while its computer was quiet, though kamar had queued its task to start anew, still says how it went
// once that computer answers again, unless somebody did something with the task meanwhile.
func TestALateRunOfATaskThatWasToStartAnewIsHeard(t *testing.T) {
	early := json.RawMessage(`{"Machine":"desk","Worktree":{"Dir":"/work/acme","Branch":"kamar/make-it"}}`)
	done := json.RawMessage(`{"Machine":"desk","Worktree":{"Dir":"/work/acme","Branch":"kamar/make-it"},"Commits":["Make it"],"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`)
	person := store.Stop{By: store.StopByUser, Name: "phone"}
	for _, tc := range []struct {
		name      string
		meanwhile func(st *store.Store, id string) error
		state     store.State
		failure   string
		want      store.State
		reply, by string
		rounds    int
	}{
		{name: "it ended done", state: store.Done, want: store.Done, rounds: 1},
		{name: "it asks the user", state: store.Waiting, want: store.Waiting, rounds: 1},
		{name: "its computer stopped kamar worker", state: store.Cancelled, failure: reason.WorkerStopped.Text("name", "desk"),
			want: store.Queued, reply: store.ComputerBack, rounds: 1},
		{name: "a person stopped kamar worker by hand", state: store.Cancelled, failure: reason.WorkerStoppedByHand.Text("name", "desk"),
			want: store.Cancelled, by: store.StopByCLI, rounds: 1},
		{name: "kamar told it to stop", state: store.Cancelled, failure: queue.ErrStopped.Error(), want: store.Queued},
		{name: "a person cancelled it", meanwhile: func(st *store.Store, id string) error {
			_, err := st.Cancel(id, person)
			return err
		}, state: store.Done, want: store.Cancelled, by: store.StopByUser},
		{name: "a person moved it", meanwhile: func(st *store.Store, id string) error {
			_, err := st.ChangeMachine(id, "")
			return err
		}, state: store.Done, want: store.Queued},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, st, url, token := server(t)
			finished := make(chan string, 1)
			s.OnFinish = func(_ context.Context, id string) { finished <- id }
			client := Client{Server: url, Token: token}
			task, _ := st.Add(store.Task{Source: "/src/acme", Text: "Make it", Machine: "desk", WantsPR: true})
			if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 1 {
				t.Fatalf("claiming the task: %v %+v", err, got)
			}
			rec := Recorder{Client: client}
			if err := rec.Progress(task.ID, early); err != nil {
				t.Fatal(err)
			}
			lapse(t, st)
			if got, _ := st.Get(task.ID); got.State != store.Queued || len(got.Report) != 0 {
				t.Fatalf("its computer quiet, it is %s with %s", got.State, got.Report)
			}
			if tc.meanwhile != nil {
				if err := tc.meanwhile(st, task.ID); err != nil {
					t.Fatal(err)
				}
			}
			// The computer is told when how the run ended was not kept, for it not to publish what the run did.
			if err := rec.Finish(task.ID, tc.state, done, tc.failure); errors.Is(err, queue.ErrNotKept) != (tc.state == store.Done && tc.want != store.Done) ||
				err != nil && !errors.Is(err, queue.ErrNotKept) {
				t.Fatalf("ending %s: %v", tc.state, err)
			}
			got, _ := st.Get(task.ID)
			var r factory.Report
			json.Unmarshal(got.Report, &r)
			by := ""
			if got.Stopped != nil {
				by = got.Stopped.By
			}
			if got.State != tc.want || got.Reply != tc.reply || by != tc.by || len(r.Rounds) != tc.rounds {
				t.Errorf("the task is %s, told %q, stopped by %q, with %s", got.State, got.Reply, by, got.Report)
			}
			if tc.want == store.Done {
				// Said again, as when the server's answer was lost on the way, it is the end the server has.
				if err := rec.Finish(task.ID, tc.state, done, tc.failure); err != nil {
					t.Errorf("ending %s again: %v", tc.state, err)
				}
				select {
				case <-finished:
				case <-time.After(10 * time.Second):
					t.Error("nobody heard that the task ended")
				}
				if replies, _ := st.RepliesOf(task.ID); len(replies) != 0 || !got.Publishing {
					t.Errorf("done, it says kamar had it go on, %+v, and publishing it: %v", replies, got.Publishing)
				}
			}
		})
	}
}

// A computer that answers again as the run still sets its worktree up goes on with that same run to its end: the setup
// and the agent run once, and the worktree stays.
func TestARunGoesOnOnceItsComputerAnswersAgain(t *testing.T) {
	s, st, url, token := server(t)
	src, seen, data := t.TempDir(), t.TempDir(), t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	setup := `pwd >> '` + seen + `/setups'; while [ ! -f '` + seen + `/go' ]; do sleep 0.05; done`
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Setup: setup, Ready: new(false)}}})
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
echo '{"type":"system","subtype":"init","session_id":"s-on"}'
echo work > work.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Worked.","session_id":"s-on","num_turns":1}'
`)
	setups := func() string {
		raw, _ := os.ReadFile(filepath.Join(seen, "setups"))
		return string(raw)
	}
	task, _ := st.Add(store.Task{Source: src, Text: "Make work.txt", Machine: "desk"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- deskWorker(url, token, data, bin).Run(ctx) }()
	defer func() {
		os.WriteFile(filepath.Join(seen, "go"), nil, 0o644)
		cancel()
		<-done
	}()
	waitState(t, st, task.ID, func(t store.Task) bool { return setups() != "" && strings.Contains(string(t.Report), `"Worktree"`) })
	lapse(t, st)
	if got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State == store.Running }); got.State != store.Running {
		t.Fatalf("once its computer answered again, the task is %s, %q: %s", got.State, got.Error, got.Report)
	}
	os.WriteFile(filepath.Join(seen, "go"), nil, 0o644)
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.Done || len(r.Rounds) != 1 || len(r.Commits) != 1 {
		t.Fatalf("the run that went on ended %s, %q: %s", got.State, got.Error, got.Report)
	}
	if n := strings.Count(setups(), "\n"); n != 1 || strings.TrimSpace(setups()) != r.Worktree.Dir {
		t.Errorf("its worktree was set up %d times, in %q", n, setups())
	}
}

// network is a computer's way to kamar's server, which a test cuts, and counts how many times the end of a task was
// lost in it.
type network struct{ cut, lost atomic.Int64 }

func (n *network) RoundTrip(r *http.Request) (*http.Response, error) {
	if n.cut.Load() == 0 {
		return http.DefaultTransport.RoundTrip(r)
	}
	if strings.HasSuffix(r.URL.Path, "/finish") {
		n.lost.Add(1)
	}
	return nil, errors.New("no network")
}

// A run that ends with no network for longer than its end is tried is heard once the network is back, though kamar had
// queued its task to start anew: it does not start again, and its pull request is opened. Not once somebody did something
// with the task meanwhile: nothing that run did is published then.
func TestARunThatEndsWithNoNetworkIsHeardOnceItIsBack(t *testing.T) {
	for _, tc := range []struct {
		name      string
		meanwhile func(st *store.Store, id string) error
		want      store.State
		setups    int
		// titles are those of the pull requests opened, each of a branch pushed.
		titles []string
	}{
		{"nobody did anything", nil, store.Done, 1, []string{"Make work.txt"}},
		{"a person cancelled it", func(st *store.Store, id string) error {
			_, err := st.Cancel(id, store.Stop{By: store.StopByUser, Name: "phone"})
			return err
		}, store.Cancelled, 1, nil},
		{"a person moved it", func(st *store.Store, id string) error {
			_, err := st.ChangeMachine(id, "")
			return err
		}, store.Queued, 1, nil},
		{"a guard added to it", func(st *store.Store, id string) error {
			_, err := st.AddToGuardTask(id, " and more")
			return err
		}, store.Done, 2, []string{"Make work.txt and more"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := offline(t)
			if tc.meanwhile != nil {
				if err := tc.meanwhile(o.st, o.task); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(300 * time.Millisecond)
			o.network.cut.Store(0)
			got := waitState(t, o.st, o.task, func(got store.Task) bool {
				return got.State == tc.want && o.setups() == tc.setups && o.idle.Load() && (tc.titles == nil || got.PRURL != "")
			})
			var titles []string
			o.pub.mu.Lock()
			defer o.pub.mu.Unlock()
			for _, pr := range o.pub.opened {
				titles = append(titles, pr.Title)
			}
			if got.State != tc.want || o.setups() != tc.setups || !o.idle.Load() || !slices.Equal(titles, tc.titles) || len(o.pub.pushed) != len(tc.titles) {
				t.Errorf("once the network is back, it is %s after %d setups, %q, with %v pushed and %q opened: %s", got.State, o.setups(), got.Error, o.pub.pushed, titles, got.Report)
			}
		})
	}
}

// A worker stopped while a run that ended waits for the network does not wait for it. The task, whose end nobody heard,
// starts anew once the worker is back, and keeps the commits of that run, which its agent is told of.
func TestAWorkerStoppedWithNoNetworkKeepsWhatItsRunDid(t *testing.T) {
	o := offline(t)
	stopped := make(chan struct{})
	go func() { o.stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("the worker, stopped, waits for the network")
	}
	o.network.cut.Store(0)
	o.start()
	got := waitState(t, o.st, o.task, func(got store.Task) bool { return got.State == store.Done && got.PRURL != "" })
	if got.State != store.Done || o.setups() != 2 || len(o.pub.opened) != 1 {
		t.Fatalf("once the worker is back, it is %s after %d setups, %q, with %d pull requests: %s", got.State, o.setups(), got.Error, len(o.pub.opened), got.Report)
	}
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	out, err := exec.Command("git", "-C", r.Worktree.Dir, "branch", "--list", "--format=%(refname:short)", "kamar-aside/"+o.task+"/*").Output()
	aside := strings.TrimSpace(string(out))
	if err != nil || aside == "" {
		t.Fatalf("the commits of the run nobody heard of are gone: %q, %v", aside, err)
	}
	if out, err := exec.Command("git", "-C", r.Worktree.Dir, "show", aside+":work.txt").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "work 1" {
		t.Errorf("the branch set aside has %q, %v", out, err)
	}
	if told, _ := os.ReadFile(filepath.Join(o.seen, "told")); !strings.Contains(string(told), aside) {
		t.Errorf("its agent is not told of %s: %s", aside, told)
	}
}

// offlineRun is a task of the desk whose run ended done with no network, after kamar had queued it to start anew, and
// whose end was tried as many times as one is.
type offlineRun struct {
	st      *store.Store
	task    string
	seen    string
	network *network
	pub     *deskPublisher
	// idle says no task runs on the desk; start has a worker run there, and stop stops it.
	idle        atomic.Bool
	start, stop func()
}

// setups is how many times a worktree of the task was set up.
func (o *offlineRun) setups() int {
	raw, _ := os.ReadFile(filepath.Join(o.seen, "setups"))
	return strings.Count(string(raw), "\n")
}

func offline(t *testing.T) *offlineRun {
	t.Helper()
	s, st, url, token := server(t)
	o := &offlineRun{st: st, seen: t.TempDir(), network: &network{}, pub: &deskPublisher{}}
	s.Tools = &mcp.Server{Store: st}
	src, data := t.TempDir(), t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	setup := `echo once >> '` + o.seen + `/setups'; while [ ! -f '` + o.seen + `/go' ]; do sleep 0.05; done`
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Setup: setup, Ready: new(false)}}})
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" >> '`+o.seen+`/told' ;; *) cat >> '`+o.seen+`/told' ;; esac
echo '{"type":"system","subtype":"init","session_id":"s-off"}'
echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.2,"resetsAt":4102444800,"status":"allowed"}}},"session_id":"s-off"}'
[ -f work.txt ] || echo "work $(wc -l < '`+o.seen+`/setups' | tr -d ' ')" > work.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Worked.","session_id":"s-off","num_turns":1}'
`)
	task, _ := st.Add(store.Task{Source: src, Text: "Make work.txt", Machine: "desk", WantsPR: true, Guard: "errors"})
	o.task = task.ID
	var w *Worker
	o.start = func() {
		w = deskWorker(url, token, data, bin)
		w.Client.HTTP, w.recordWait = &http.Client{Transport: o.network}, time.Millisecond
		w.Exec.Publisher = func(context.Context, string) (factory.Publisher, error) { return o.pub, nil }
		w.Running = func(ids []string, _ bool) { o.idle.Store(len(ids) == 0) }
		o.stop = run(t, w)
	}
	o.start()
	t.Cleanup(func() { os.WriteFile(filepath.Join(o.seen, "go"), nil, 0o644) })
	waitState(t, st, task.ID, func(t store.Task) bool { return o.setups() == 1 && strings.Contains(string(t.Report), `"Worktree"`) })
	o.network.cut.Store(1)
	lapse(t, st)
	waitState(t, st, task.ID, func(store.Task) bool { return w.away.Load() })
	os.WriteFile(filepath.Join(o.seen, "go"), nil, 0o644)
	// Its end is tried seven times, for about two minutes with the waits kamar worker has.
	waitState(t, st, task.ID, func(store.Task) bool { return o.network.lost.Load() >= 7 })
	if got := o.network.lost.Load(); got != 7 {
		t.Fatalf("the end of the task was tried %d times", got)
	}
	return o
}

// startAnew has the desk go quiet once before the agent of the task starts, so that it starts anew there and waits for a
// person the next time.
func startAnew(t *testing.T, st *store.Store, client Client, id string) {
	t.Helper()
	if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 1 {
		t.Fatalf("claiming the task: %v %+v", err, got)
	}
	if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1, Running: []string{id}}); err != nil || len(got.Stop) != 0 {
		t.Fatalf("saying the desk runs the task: %v %+v", err, got)
	}
	lapse(t, st)
	if got, _ := st.Get(id); got.State != store.Queued {
		t.Fatalf("cut once before its agent started, the task is %s", got.State)
	}
}

// lapse has kamar take back the task whose computer went quiet; kamar keeps leases to the second, so it looks a second
// ahead.
func lapse(t *testing.T, st *store.Store) {
	t.Helper()
	if n, err := st.Lapse(-time.Second); err != nil || n != 1 {
		t.Fatalf("lapsing the task = %d, %v", n, err)
	}
}
