package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// server is kamar's server with one paired device, the computer's, and its token.
func server(t *testing.T) (*api.Server, *store.Store, string, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &api.Server{Store: st, Data: t.TempDir()}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	p, err := st.StartPairing("desk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApprovePairing(p.Code); err != nil {
		t.Fatal(err)
	}
	token, err := st.ClaimPairing(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s, st, srv.URL, token
}

func TestAComputerRunsTheTasksMeantForIt(t *testing.T) {
	s, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(src, "README.md"), []byte("hi\n"), 0o644)
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "init")

	bin := filepath.Join(t.TempDir(), "claude")
	prompts := t.TempDir()
	os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > "`+prompts+`/$$" ;; *) cat > "`+prompts+`/$$" ;; esac
if grep -q "The work is over" "`+prompts+`/$$"; then
	echo '{"type":"result","subtype":"success","is_error":false,"result":"{\"notes\":[{\"name\":\"made\",\"description\":\"made.txt is made here\",\"kind\":\"pitfall\",\"body\":\"Keep it.\"}]}","session_id":"s1"}'
	exit 0
fi
if grep -q "Kamar keeps on its own the ones you approve" "`+prompts+`/$$"; then
	prev=""; for a in "$@"; do [ "$prev" = "--add-dir" ] && cat "$a/projects/desk/a.md" > "`+prompts+`/brain"; prev=$a; done
	echo '{"type":"result","subtype":"success","is_error":false,"result":"","session_id":"n1","structured_output":{"verdicts":[{"name":"made","keep":true,"why":"true"}]}}'
	exit 0
fi
all="$*"; prev=""; for a in "$@"; do if [ "$prev" = --settings ] && [ -f "$a" ]; then all="$all $(cat "$a")"; fi; prev=$a; done
case "$all" in *"task-notes"*"--shelf' 'desk'"*) touch "`+prompts+`/shelf" ;; esac
echo made here > made.txt
echo '{"type":"system","subtype":"init","session_id":"s1"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Writing made.txt"}]},"session_id":"s1"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
	s.Config = config.Fixed(config.Config{})
	s.NotesFor = func(context.Context, store.Task) memory.Work {
		return memory.Work{Text: "BRAIN NOTES for the desk", Paths: []string{"projects/desk/a.md"}}
	}
	s.BrainFor = func(context.Context, store.Task) map[string]string {
		return map[string]string{"projects/desk/a.md": "THE DESK'S SHELF"}
	}
	s.ShelvesFor = func(context.Context, store.Task) []string { return []string{"desk"} }

	server, _ := st.Add(store.Task{Source: src, Text: "Stay on the server"})
	desk, _ := st.Add(store.Task{Source: src, Text: "Make a file\n\nOn the desk.", Machine: "desk"})

	var mu sync.Mutex
	var lines []string
	w := &Worker{
		Client:  Client{Server: url, Token: token},
		Machine: "desk",
		Slots:   2,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, Kamar: "/kamar",
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		// The worker says what each task does from the task's own goroutine.
		Say:      func(l string) { mu.Lock(); lines = append(lines, l); mu.Unlock() },
		LogEvery: 50 * time.Millisecond,
		Wait:     time.Second,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	deadline := time.Now().Add(20 * time.Second)
	var got store.Task
	for time.Now().Before(deadline) {
		got, _ = st.Get(desk.ID)
		if got.State != store.Queued && got.State != store.Running {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done

	if got.State != store.Done || got.Worker == "" || len(got.Report) == 0 {
		t.Fatalf("the desk's task = %+v\nworker said %v", got, lines)
	}
	if other, _ := st.Get(server.ID); other.State != store.Queued {
		t.Errorf("the computer ran the server's task: %+v", other)
	}
	logs, _ := filepath.Glob(filepath.Join(s.Data, "runs", desk.ID, "*.jsonl"))
	if len(logs) == 0 {
		t.Fatalf("no log reached the server")
	}
	data, _ := os.ReadFile(logs[0])
	if !strings.Contains(string(data), "Writing made.txt") || !strings.HasSuffix(string(data), "\n") {
		t.Errorf("the server's log of the run:\n%s", data)
	}
	ms, _ := st.Machines()
	if len(ms) != 1 || ms[0].Name != "desk" || ms[0].Slots != 2 {
		t.Errorf("machines = %+v", ms)
	}
	if !strings.Contains(strings.Join(lines, "\n"), desk.ID+" started: Make a file") {
		t.Errorf("the worker said %v", lines)
	}
	var said []string
	files, _ := os.ReadDir(prompts)
	for _, f := range files {
		data, _ := os.ReadFile(filepath.Join(prompts, f.Name()))
		said = append(said, string(data))
	}
	if all := strings.Join(said, "\n"); !strings.Contains(all, "BRAIN NOTES for the desk") || !strings.Contains(all, "The work is over") {
		t.Errorf("the desk's agent did not read the brain's notes or say what it learned:\n%s", all)
	}
	if !strings.Contains(string(got.Report), `"Learned":[{"name":"made"`) {
		t.Errorf("what the desk's agent learned did not reach the server: %s", got.Report)
	}
	if !strings.Contains(string(got.Report), `"NoteVerdicts":[{"name":"made","keep":true`) {
		t.Errorf("the desk did not have the notes reviewed: %s", got.Report)
	}
	if b, _ := os.ReadFile(filepath.Join(prompts, "brain")); string(b) != "THE DESK'S SHELF" {
		t.Errorf("the reviewer of the notes on the desk read %q, not the brain the server sent", b)
	}
	if _, err := os.Stat(filepath.Join(prompts, "shelf")); err != nil {
		t.Error("the desk's agent did not get the hook with the shelf of the task's repository the server sent")
	}
}

func TestAComputerStopsWhatItIsAskedTo(t *testing.T) {
	_, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(bin, []byte("#!/bin/sh\ncase \" $* \" in *\" --input-format stream-json \"*) read -r _ ;; *) cat > /dev/null ;; esac\necho '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"s\"}'\nexec sleep 30\n"), 0o755)
	task, _ := st.Add(store.Task{Source: src, Text: "Take long", Machine: "desk"})
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin, Grace: 200 * time.Millisecond},
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond, Wait: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for i := 0; i < 200; i++ {
		if got, _ := st.Get(task.ID); got.State == store.Running {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, err := st.Cancel(task.ID, store.Stop{By: store.StopByUser}); err != nil {
		t.Fatal(err)
	}
	var got store.Task
	for i := 0; i < 400; i++ {
		if got, _ = st.Get(task.ID); got.State != store.Running {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if got.State != store.Cancelled {
		t.Errorf("after asking to stop it, the task is %s: %s", got.State, got.Error)
	}
	cancel()
	<-done
}

func TestAComputerRunsTheServersKamar(t *testing.T) {
	s, _, url, token := server(t)
	s.Version = "v2"
	c := Client{Server: url, Token: token}
	path := filepath.Join(t.TempDir(), "kamar")
	version, err := c.Download(context.Background(), path)
	self, _ := os.Executable()
	want, _ := os.ReadFile(self)
	got, _ := os.ReadFile(path)
	if err != nil || version != "v2" || len(got) != len(want) {
		t.Fatalf("downloading the server's kamar: %q, %d bytes of %d, %v", version, len(got), len(want), err)
	}

	asked := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &Worker{Client: c, Machine: "desk", Slots: 1, Wait: 100 * time.Millisecond,
		Version: "v1", Platform: runtime.GOOS + "/" + runtime.GOARCH,
		Update: func(_ context.Context, v string) error { asked <- v; cancel(); return nil }}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case v := <-asked:
		if v != "v2" {
			t.Errorf("updated to %q", v)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the computer kept its own kamar")
	}
	<-done

	// For another platform's kamar, the worker hears of v2 in a few answers of the server and updates to none of them.
	w.Platform, w.Update = "darwin/arm64", func(context.Context, string) error { t.Error("updated to another platform's kamar"); return nil }
	ctx2, cancel2 := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel2()
	claims := &claimCounter{after: 3, then: cancel2}
	w.Client.HTTP = &http.Client{Transport: claims}
	w.Run(ctx2)
	if claims.n.Load() < 3 {
		t.Errorf("the worker read %d answers of the server", claims.n.Load())
	}
}

// claimCounter counts the answers to the worker's claims for work, and calls then once there were after of them.
type claimCounter struct {
	n     atomic.Int32
	after int32
	then  func()
}

func (c *claimCounter) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && res.StatusCode == http.StatusOK && strings.HasSuffix(r.URL.Path, "/worker/claim") && c.n.Add(1) == c.after {
		c.then()
	}
	return res, err
}

func TestAComputerTriesAFailedUpdateAgain(t *testing.T) {
	s, _, url, token := server(t)
	s.Version = "v2"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tries := 0
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1, Wait: 50 * time.Millisecond,
		Version: "v1", Platform: runtime.GOOS + "/" + runtime.GOARCH, RetryUpdate: 10 * time.Millisecond, Say: func(string) {},
		Update: func(context.Context, string) error {
			if tries++; tries == 2 {
				cancel()
			}
			return errors.New("text file busy")
		}}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the computer kept its old kamar after an update failed")
	}
}

func TestAComputerWaitsLongerEachTimeAnUpdateFails(t *testing.T) {
	s, _, url, token := server(t)
	s.Version = "v2"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := &stepClock{at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), step: 25 * time.Millisecond}
	var said []string
	var tries []time.Time
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1, Wait: 10 * time.Millisecond,
		Version: "v1", Platform: runtime.GOOS + "/" + runtime.GOARCH, RetryUpdate: 100 * time.Millisecond, now: clock.now,
		Say: func(s string) { said = append(said, s) },
		Update: func(context.Context, string) error {
			if tries = append(tries, clock.at); len(tries) == 4 {
				cancel()
			}
			return errors.New("disk full")
		}}
	w.Run(ctx)
	if len(tries) != 4 {
		t.Fatalf("tried %d times", len(tries))
	}
	// Each try comes once its wait has passed, and before the next, longer wait would have.
	for i, wait := range []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond} {
		if gap := tries[i+1].Sub(tries[i]); gap < wait || gap >= 2*wait {
			t.Errorf("try %d came %s after the one before, which said it waits %s", i+2, gap, wait)
		}
	}
	for _, wait := range []string{"100ms", "200ms", "400ms", "800ms"} {
		if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "tries again in "+wait) }) {
			t.Errorf("did not say it tries again in %s: %q", wait, said)
		}
	}
}

// stepClock is a worker's clock that moves by step each time it is read, so that how far it gets depends on how many
// times the worker looks at it and not on how fast the computer runs.
type stepClock struct {
	at   time.Time
	step time.Duration
}

func (c *stepClock) now() time.Time {
	c.at = c.at.Add(c.step)
	return c.at
}

// slowTask is a task for the desk that runs until its agent is stopped or until it finds the file release in its
// folder, with the computer's worker for it.
func slowTask(t *testing.T, st *store.Store, url, token string) (store.Task, *Worker, string) {
	t.Helper()
	src, w, release := slowWorker(t, url, token)
	task, _ := st.Add(store.Task{Source: src, Text: "Take long", Machine: "desk"})
	return task, w, release
}

// slowWorker is the desk's worker for tasks of a repository it gives, whose agents run until they find the file
// release.
func slowWorker(t *testing.T, url, token string) (string, *Worker, string) {
	t.Helper()
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	release := filepath.Join(t.TempDir(), "release")
	bin := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
echo '{"type":"system","subtype":"init","session_id":"s"}'
while [ ! -e "`+release+`" ]; do sleep 0.05; done
echo '{"type":"result","subtype":"success","is_error":false,"result":"Nothing to do.","session_id":"s","num_turns":1}'
`), 0o755)
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin, Grace: 200 * time.Millisecond},
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond, Wait: time.Second, DrainEvery: 50 * time.Millisecond}
	return src, w, release
}

func waitState(t *testing.T, st *store.Store, id string, until func(store.Task) bool) store.Task {
	t.Helper()
	var got store.Task
	for range 400 {
		if got, _ = st.Get(id); until(got) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	return got
}

func TestAComputerAskedToDrainFinishesItsTasksFirst(t *testing.T) {
	_, st, url, token := server(t)
	task, w, release := slowTask(t, st, url, token)
	drain := make(chan struct{})
	var mu sync.Mutex
	var said []string
	var states []string
	w.Drain = drain
	w.Say = func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() }
	w.Running = func(ids []string, draining bool) {
		mu.Lock()
		states = append(states, fmt.Sprintf("%v %v", ids, draining))
		mu.Unlock()
	}
	done := make(chan error, 1)
	go func() { done <- w.Run(context.Background()) }()
	if got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State == store.Running }); got.State != store.Running {
		t.Fatalf("the task did not start: %s", got.State)
	}
	close(drain)
	more, _ := st.Add(store.Task{Source: task.Source, Text: "Wait for the next run", Machine: "desk"})
	select {
	case <-done:
		t.Fatal("the worker stopped before its task ended")
	case <-time.After(time.Second):
	}
	if got, _ := st.Get(task.ID); got.State != store.Running {
		t.Fatalf("while draining, the task is %s: %s", got.State, got.Error)
	}
	os.WriteFile(release, nil, 0o644)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the worker did not stop once its task ended")
	}
	if got, _ := st.Get(task.ID); got.State == store.Running || got.State == store.Failed || got.State == store.Cancelled {
		t.Errorf("the task the worker ran while draining is %s: %s", got.State, got.Error)
	}
	if got, _ := st.Get(more.ID); got.State != store.Queued {
		t.Errorf("a draining worker took a new task: %s", got.State)
	}
	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(said, "\n")
	if !strings.Contains(all, "it waits for 1 task to end: "+task.ID) {
		t.Errorf("the worker did not say what it waits for:\n%s", all)
	}
	if !slices.Contains(states, fmt.Sprintf("[%s] true", task.ID)) || states[len(states)-1] != "[] true" {
		t.Errorf("the worker's states: %q", states)
	}
}

func TestAComputerDrainsAtOnceWithNoTasks(t *testing.T) {
	_, _, url, token := server(t)
	drain := make(chan struct{})
	close(drain)
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1, Wait: time.Second, Drain: drain}
	done := make(chan error, 1)
	go func() { done <- w.Run(context.Background()) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("an idle worker asked to drain kept running")
	}
}

func TestAComputerDrainingRunsTheTaskItsClaimBrings(t *testing.T) {
	_, st, url, token := server(t)
	src, w, release := slowWorker(t, url, token)
	os.WriteFile(release, nil, 0o644)
	// The longest a claim waits, so that the one under way still waits when the task comes.
	w.Wait = 25 * time.Second
	claims := &claimCounter{after: -1}
	w.Client.HTTP = &http.Client{Transport: claims}
	drain := make(chan struct{})
	var mu sync.Mutex
	var said []string
	w.Drain = drain
	w.Say = func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() }
	done := make(chan error, 1)
	go func() { done <- w.Run(context.Background()) }()
	// The worker waits for work with the server, which has none yet, when it is asked to drain and the task comes: the
	// server keeps the computer as soon as its claim reaches it.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if ms, _ := st.Machines(); len(ms) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the worker's claim never reached the server")
		}
	}
	close(drain)
	task, _ := st.Add(store.Task{Source: src, Text: "Come while draining", Machine: "desk"})
	if n := claims.n.Load(); n != 0 {
		t.Fatalf("the server answered %d claims before the task came, not none", n)
	}
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the worker did not stop once the task its claim brought ended")
	}
	got, _ := st.Get(task.ID)
	if got.Worker == "" || got.State == store.Queued || got.State == store.Running || got.State == store.Failed || got.State == store.Cancelled {
		t.Errorf("the task the claim brought while draining is %s: %q", got.State, got.Error)
	}
	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(said, "\n")
	if !strings.Contains(all, task.ID+" started") || !strings.Contains(all, task.ID+" ended while stopping") {
		t.Errorf("the worker said:\n%s", all)
	}
}

// kamar worker stopped with a task running, as by hand to update it or when its computer shuts down, has the task go
// on there once it is back: kamar, not a person, has its agent go on in its session from the round it cut.
func TestATaskOfAComputerWhoseWorkerIsStoppedGoesOnThereOnceItIsBack(t *testing.T) {
	_, st, url, token := server(t)
	task, w, release := slowTask(t, st, url, token)
	var mu sync.Mutex
	var said []string
	w.Say = func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	if got := waitState(t, st, task.ID, func(t store.Task) bool {
		return t.State == store.Running && strings.Contains(string(t.Report), `"SessionID":"s"`)
	}); got.State != store.Running {
		t.Fatalf("the task did not start: %s", got.State)
	}
	cancel()
	<-done
	got, _ := st.Get(task.ID)
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.Queued || got.Reply != store.ComputerBack || got.Error != "" || got.Machine != "desk" ||
		len(r.Rounds) != 1 || !r.Rounds[0].Cut || r.Rounds[0].Agent.SessionID != "s" {
		t.Fatalf("after stopping the worker, the task is %s told %q: %q %s", got.State, got.Reply, got.Error, got.Report)
	}
	if replies, _ := st.RepliesOf(task.ID); len(replies) != 1 || replies[0].By != store.ByKamar {
		t.Errorf("kamar's going on was kept as %+v", replies)
	}
	mu.Lock()
	if all := strings.Join(said, "\n"); !strings.Contains(all, "stopped with 1 task running: "+task.ID+" cut, to go on here once kamar worker is back") {
		t.Errorf("the worker did not say it cut its task:\n%s", all)
	}
	mu.Unlock()

	// kamar worker is back, updated or not, with what the computer kept.
	os.WriteFile(release, nil, 0o644)
	back := &Worker{Client: w.Client, Machine: w.Machine, Slots: w.Slots, Exec: w.Exec, LogEvery: w.LogEvery, Wait: w.Wait, DrainEvery: w.DrainEvery}
	ctx, cancel = context.WithCancel(context.Background())
	go func() { done <- back.Run(ctx) }()
	got = waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	cancel()
	<-done
	json.Unmarshal(got.Report, &r)
	if got.State == store.Queued || got.State == store.Running || got.State == store.Failed || got.State == store.Cancelled ||
		len(r.Rounds) < 2 || !r.Rounds[0].Cut || r.Rounds[1].Told != store.ComputerBack || r.Rounds[1].Agent.SessionID != "s" {
		t.Errorf("once the worker was back the task went on to %s: %q %s", got.State, got.Error, got.Report)
	}
}

func TestAComputerGivesATaskThatDoesNotLearnTheNotesOfItsShelf(t *testing.T) {
	s, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	said := t.TempDir()
	os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > "`+said+`/prompt-$$" ;; *) cat > /dev/null ;; esac
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "`+said+`/args-$$"
echo made > made.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
	no := false
	s.Config = config.Fixed(config.Config{Learn: &no})
	s.NotesFor = func(context.Context, store.Task) memory.Work {
		return memory.Work{Text: "BRAIN NOTES", Repo: "desk-app"}
	}
	s.ShelvesFor = func(context.Context, store.Task) []string { return []string{"desk"} }
	s.ShelfNotesFor = func(context.Context, store.Task) map[string]memory.NoteCopy {
		return map[string]memory.NoteCopy{"projects/desk/a.md": {Content: "---\nname: a\ndescription: the desk's note\nkind: pitfall\n---\nA.\n"}}
	}
	task, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk"})
	data := t.TempDir()
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: data, Runner: agent.Runner{Binary: bin}, Kamar: "/kamar",
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond, Wait: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	var got store.Task
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if got, _ = st.Get(task.ID); got.State != store.Queued && got.State != store.Running {
			break
		}
	}
	cancel()
	<-done
	if got.State != store.Done {
		t.Fatalf("the task = %+v", got)
	}
	var all []string
	files, _ := os.ReadDir(said)
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(said, f.Name()))
		all = append(all, string(b))
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"'task-notes'", "'--repo-name' 'desk-app'", "'--shelf' 'desk'", " note search --brain "} {
		if !strings.Contains(text, want) {
			t.Errorf("the desk's agent did not get %q:\n%s", want, text)
		}
	}
	if b, err := os.ReadFile(filepath.Join(factory.TaskBrainDir(data, task.ID), "projects", "desk", "a.md")); err != nil || !strings.Contains(string(b), "the desk's note") {
		t.Errorf("the note of the shelf is not where the hook and the search read it: %v", err)
	}
}

func TestAComputerRunsATasksAgentsWithTheModelAndEffortOfTheServer(t *testing.T) {
	s, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	said := t.TempDir()
	os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "`+said+`/args-$$"
echo made > made.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
	no := false
	s.Config = config.Fixed(config.Config{Learn: &no, Agents: config.Agents{Task: config.AgentRun{Model: "m-desk", Effort: "high"}}})
	task, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk"})
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond, Wait: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	var got store.Task
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if got, _ = st.Get(task.ID); got.State != store.Queued && got.State != store.Running {
			break
		}
	}
	cancel()
	<-done
	if got.State != store.Done {
		t.Fatalf("the task = %+v", got)
	}
	files, _ := os.ReadDir(said)
	if len(files) == 0 {
		t.Fatal("no agent ran")
	}
	b, _ := os.ReadFile(filepath.Join(said, files[0].Name()))
	if !strings.Contains(string(b), "--model\nm-desk\n") || !strings.Contains(string(b), "--effort\nhigh\n") {
		t.Errorf("the desk's agent ran with:\n%s", b)
	}
	var r factory.Report
	if err := json.Unmarshal(got.Report, &r); err != nil || len(r.Rounds) == 0 || r.Rounds[0].Agent.Model != "m-desk" || r.Rounds[0].Agent.Effort != "high" {
		t.Errorf("the server did not keep what the run ran with: %v %+v", err, r.Rounds)
	}
}

func TestAComputerLogsWhyItCouldNotTakeADecision(t *testing.T) {
	_, st, url, token := server(t)
	src, w, _ := slowWorker(t, url, token)
	bin := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"QUESTION FOR THE USER\n{\"question\": \"Which?\", \"options\": [{\"label\": \"A\"}], \"recommended\": 1}","session_id":"s","num_turns":1}'
`), 0o755)
	w.Exec.Factory.Runner.Binary = bin
	var mu sync.Mutex
	var said []string
	w.Say = func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() }
	task, _ := st.Add(store.Task{Source: src, Text: "Ask", Machine: "desk"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State == store.Waiting })
	logged := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(said, "\n") }
	for range 200 {
		if strings.Contains(logged(), task.ID+" ended") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	<-done
	if got.State != store.Waiting {
		t.Fatalf("the task is %s: %s", got.State, got.Error)
	}
	for _, n := range []string{"1", "2"} {
		if want := task.ID + " asked in round " + n + " with a decision kamar could not take: it has 1 options, not 2 to 4"; !strings.Contains(logged(), want) {
			t.Errorf("the computer's log lacks %q:\n%s", want, logged())
		}
	}
}

func TestEachRoundOnAComputerPassesTheGatesTheServerHasAsItStarts(t *testing.T) {
	s, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
echo more >> made.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
	// The first round's gate changes kamar.yaml, as someone does in Settings while the task works, and fails.
	dir := t.TempDir()
	file, next := filepath.Join(dir, "kamar.yaml"), filepath.Join(dir, "next.yaml")
	write := func(path, gate string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("learn: false\nrepos:\n  - source: "+src+"\n    gates: ["+gate+"]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(next, `"newest= true"`)
	write(file, `"new= cp '`+next+`' '`+file+`'; false"`)
	var err error
	if s.Config, err = config.Open(file); err != nil {
		t.Fatal(err)
	}
	task, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk", Gates: gates.Parse([]string{"old= false"})})
	own, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk", Gates: gates.Parse([]string{"mine= true"}), OwnGates: true})
	run(t, &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond, Wait: 200 * time.Millisecond})
	for id, want := range map[string]string{task.ID: "new newest", own.ID: "mine"} {
		got := waitState(t, st, id, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
		var r factory.Report
		if err := json.Unmarshal(got.Report, &r); err != nil || got.State != store.Done {
			t.Fatalf("the task ended %s, %v: %s", got.State, err, got.Error)
		}
		var ran []string
		for _, rd := range r.Rounds {
			for _, g := range rd.Gates {
				ran = append(ran, g.Gate.Name)
			}
		}
		if strings.Join(ran, " ") != want {
			t.Errorf("the rounds ran %v, not %s", ran, want)
		}
	}
}

// gatesDown is a network where the first down requests for a task's gates do not reach the server; onFirst runs before
// the first of them.
type gatesDown struct {
	down    int64
	asked   atomic.Int64
	onFirst func()
}

func (g *gatesDown) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.HasSuffix(r.URL.Path, "/gates") {
		return http.DefaultTransport.RoundTrip(r)
	}
	n := g.asked.Add(1)
	if n == 1 {
		g.onFirst()
	}
	if n <= g.down {
		return nil, errors.New("no network")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestARoundAsksAgainForItsGatesAndSaysWhenItPassesThoseItLastHad(t *testing.T) {
	for _, c := range []struct {
		name string
		down int64
		want string
		says bool
	}{
		{"the server is back in a while", 3, "new", false},
		{"the server does not answer", 7, "old", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, st, url, token := server(t)
			src := t.TempDir()
			git(t, src, "init", "--quiet", "--initial-branch=main")
			git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
			bin := filepath.Join(t.TempDir(), "claude")
			os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
echo made > made.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
			file := filepath.Join(t.TempDir(), "kamar.yaml")
			write := func(gate string) {
				if err := os.WriteFile(file, []byte("learn: false\nrepos:\n  - source: "+src+"\n    gates: [\""+gate+"= true\"]\n"), 0o600); err != nil {
					t.Error(err)
				}
			}
			write("old")
			var err error
			if s.Config, err = config.Open(file); err != nil {
				t.Fatal(err)
			}
			// The repository's gates change once the desk has the task and before its round starts.
			network := &gatesDown{down: c.down, onFirst: func() { write("new") }}
			task, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk"})
			var mu sync.Mutex
			var said []string
			run(t, &Worker{Client: Client{Server: url, Token: token, HTTP: &http.Client{Transport: network}}, Machine: "desk", Slots: 1,
				Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
					Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
				LogEvery: 50 * time.Millisecond, Wait: 200 * time.Millisecond, recordWait: time.Millisecond,
				Say: func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() }})
			got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
			var r factory.Report
			if err := json.Unmarshal(got.Report, &r); err != nil || len(r.Rounds) != 1 || len(r.Rounds[0].Gates) != 1 {
				t.Fatalf("the task ended %s, %v: %+v", got.State, err, r.Rounds)
			}
			if ran := r.Rounds[0].Gates[0].Gate.Name; ran != c.want {
				t.Errorf("the round ran %s, not %s", ran, c.want)
			}
			mu.Lock()
			all := strings.Join(said, "\n")
			mu.Unlock()
			if strings.Contains(all, task.ID+": this round passes the gates kamar's server last gave") != c.says {
				t.Errorf("the desk said:\n%s", all)
			}
			t.Logf("asked %d times, it ran %s; the desk said:\n%s", network.asked.Load(), r.Rounds[0].Gates[0].Gate.Name, all)
		})
	}
}
