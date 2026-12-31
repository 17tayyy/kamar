package remote

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// desk is a kamar worker on the desk whose agents, once open is there, make a file and end.
type desk struct {
	*Worker
	src, open string

	mu   sync.Mutex
	said []string
	most int
}

func newDesk(t *testing.T, url, token string, slots int, patience time.Duration) *desk {
	t.Helper()
	d := &desk{src: t.TempDir(), open: filepath.Join(t.TempDir(), "open")}
	git(t, d.src, "init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(d.src, "README.md"), []byte("hi\n"), 0o644)
	git(t, d.src, "add", ".")
	git(t, d.src, "commit", "--quiet", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
IFS= read -r line
n=0
while [ ! -e "`+d.open+`" ] && [ $n -lt 400 ]; do sleep 0.05; n=$((n+1)); done
echo made > made.txt
echo '{"type":"system","subtype":"init","session_id":"s1"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`)
	d.Worker = &Worker{
		Client:  Client{Server: url, Token: token, HTTP: &http.Client{Timeout: patience}},
		Machine: "desk",
		Slots:   slots,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, Kamar: "/kamar",
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		Say: func(l string) { d.mu.Lock(); d.said = append(d.said, l); d.mu.Unlock() },
		Running: func(ids []string, _ bool) {
			d.mu.Lock()
			d.most = max(d.most, len(ids))
			if d.most == slots {
				os.WriteFile(d.open, nil, 0o644)
			}
			d.mu.Unlock()
		},
		LogEvery: 50 * time.Millisecond,
		Wait:     100 * time.Millisecond,
	}
	return d
}

// timedOut says whether a line of the desk's says it stopped waiting for an answer.
func timedOut(line string) bool { return strings.Contains(line, "Client.Timeout") }

// runs has the desk work until the tasks end done, each with one run and none ever left to a person or cut.
func (d *desk) runs(t *testing.T, st *store.Store, tasks ...store.Task) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); d.Run(ctx) }()
	defer func() { cancel(); <-stopped }()
	left := slices.Clone(tasks)
	for deadline := time.Now().Add(15 * time.Second); len(left) > 0; time.Sleep(20 * time.Millisecond) {
		left = slices.DeleteFunc(left, func(task store.Task) bool {
			got, _ := st.Get(task.ID)
			if got.State != store.Queued && got.State != store.Running && got.State != store.Done {
				t.Fatalf("%q is %s: %s", task.Text, got.State, got.Error)
			}
			return got.State == store.Done
		})
		if time.Now().After(deadline) {
			d.mu.Lock()
			defer d.mu.Unlock()
			for _, task := range left {
				got, _ := st.Get(task.ID)
				t.Errorf("%q never ended: the server has it %s on %q", task.Text, got.State, got.Machine)
			}
			t.Fatalf("the desk said %s", strings.Join(d.said, "\n"))
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, task := range tasks {
		if n := len(slices.DeleteFunc(slices.Clone(d.said), func(l string) bool { return !strings.HasPrefix(l, task.ID+" started: ") })); n != 1 {
			t.Errorf("%q ran %d times:\n%s", task.Text, n, strings.Join(d.said, "\n"))
		}
		if rs, err := st.RepliesOf(task.ID); err != nil || len(rs) != 0 {
			t.Errorf("%q went on after a cut: %+v %v", task.Text, rs, err)
		}
	}
}

func TestATaskWhoseAnswerIsLostIsHandedAgain(t *testing.T) {
	s, st, _, token := server(t)
	h := s.Handler()
	var claims atomic.Int32
	var lost atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/worker/claim" || claims.Add(1) != 1 {
			h.ServeHTTP(w, r)
			return
		}
		// The desk stops waiting before the first answer gets there.
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		lost.Store(strings.Contains(rec.Body.String(), "Make it"))
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	d := newDesk(t, srv.URL, token, 1, 500*time.Millisecond)
	task, _ := st.Add(store.Task{Source: d.src, Text: "Make it", Machine: "desk"})
	d.runs(t, st, task)
	if !lost.Load() {
		t.Error("the answer that was lost carried no task")
	}
}

// A task that takes several times what the desk waits for an answer to ready is readied once, and handed once it is.
func TestATaskSlowerToReadyThanItsComputerWaitsIsReadiedOnce(t *testing.T) {
	for name, c := range map[string]struct {
		// kamar is how long the server waits for a task to be readied before it answers, and desk how long the desk
		// waits for any answer: long enough, when none is to be late, for a loaded computer.
		kamar, desk time.Duration
	}{"the desk stops waiting": {0, 400 * time.Millisecond}, "kamar answers before": {100 * time.Millisecond, time.Second}} {
		t.Run(name, func(t *testing.T) {
			s, st, url, token := server(t)
			s.ReadyWait = c.kamar
			var mu sync.Mutex
			readied := map[string]int{}
			s.NotesFor = func(_ context.Context, task store.Task) memory.Work {
				mu.Lock()
				readied[task.Text]++
				mu.Unlock()
				time.Sleep(1200 * time.Millisecond)
				return memory.Work{}
			}
			d := newDesk(t, url, token, 1, c.desk)
			first, _ := st.Add(store.Task{Source: d.src, Text: "Make it", Machine: "desk"})
			second, _ := st.Add(store.Task{Source: d.src, Text: "Make another", Machine: "desk"})
			d.runs(t, st, first, second)
			if readied["Make it"] != 1 || readied["Make another"] != 1 {
				t.Errorf("the tasks were readied %v times, want once each", readied)
			}
			if left := slices.ContainsFunc(d.said, timedOut); left != (c.kamar == 0) {
				t.Errorf("the desk stopped waiting for an answer: %t\n%s", left, strings.Join(d.said, "\n"))
			}
		})
	}
}

// What says whether a task still has to run is GitHub, which may hang and take what asks it past its context: the desk
// gets its tasks all the same, each before it stops waiting.
func TestATaskNobodySaysIsStaleInTimeIsHanded(t *testing.T) {
	s, st, url, token := server(t)
	s.ReadyWait = 400 * time.Millisecond
	hung := make(chan struct{})
	t.Cleanup(func() { close(hung) })
	var asked atomic.Int32
	s.Stale = func(context.Context, store.Task) bool { asked.Add(1); <-hung; return false }
	d := newDesk(t, url, token, 2, 1200*time.Millisecond)
	first, _ := st.Add(store.Task{Source: d.src, Text: "Make it", Machine: "desk"})
	second, _ := st.Add(store.Task{Source: d.src, Text: "Make another", Machine: "desk"})
	d.runs(t, st, first, second)
	if asked.Load() < 2 {
		t.Errorf("only %d tasks were asked for", asked.Load())
	}
	if slices.ContainsFunc(d.said, timedOut) {
		t.Errorf("an answer took longer than the desk waits:\n%s", strings.Join(d.said, "\n"))
	}
}

// A git that hangs in a clone of kamar's keeps no task from its computer for longer than readying one may take: it goes
// with its notes, without saying which are to review.
func TestATaskWhoseReadyingHangsIsHandedAtItsLimit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	s, st, url, token := server(t)
	s.ReadyWait, s.ReadyLimit = 200*time.Millisecond, time.Second
	d := newDesk(t, url, token, 1, 1200*time.Millisecond)
	clone := repo.CloneDir(s.Data, d.src)
	git(t, d.src, "clone", "--quiet", d.src, clone)
	git(t, d.src, "remote", "add", "origin", "https://github.com/acme/web.git")
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: d.src}}})
	brain := &strange.Strange{Store: st, Data: s.Data, Config: s.Config}
	st.PutBrain("remotes.yaml", []byte("acme/web:\n  project: web\n"), "", "pc", "push")
	st.PutBrain("projects/web/hi.md", []byte("---\nname: hi\ndescription: It says hi\nkind: decision\nscope: project:web\n"+
		"sources:\n  - file:"+filepath.Base(clone)+"/README.md\nverified: 2020-01-01\n---\n\nIt says hi.\n"), "", "pc", "push")
	var notes []string
	s.NotesFor = func(ctx context.Context, task store.Task) memory.Work {
		w := brain.NotesFor(ctx, task)
		notes = append(notes, w.Text)
		return w
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin, hangs := t.TempDir(), filepath.Join(t.TempDir(), "hangs")
	os.WriteFile(hangs, nil, 0o644)
	t.Cleanup(func() { os.Remove(hangs) })
	exetest.Write(t, filepath.Join(bin, "git"), `#!/bin/sh
case "$*" in *"`+clone+`"*" log "*) echo asked >> "`+hangs+`.asked"; while [ -e "`+hangs+`" ]; do sleep 0.05; done;; esac
exec "`+real+`" "$@"
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	task, _ := st.Add(store.Task{Source: d.src, Text: "Make it", Machine: "desk"})
	d.runs(t, st, task)
	if _, err := os.Stat(hangs + ".asked"); err != nil {
		t.Errorf("git was not asked when the file changed: %v", err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "It says hi.") || strings.Contains(notes[0], "to review") {
		t.Errorf("the task went with the notes %q", notes)
	}
}

// Five tasks that each take a third of what the desk waits for an answer to ready, as 20 seconds of its 60.
func TestAComputerWithFiveSlotsGetsFiveTasksSlowToReady(t *testing.T) {
	s, st, url, token := server(t)
	s.NotesFor = func(context.Context, store.Task) memory.Work {
		time.Sleep(400 * time.Millisecond)
		return memory.Work{}
	}
	d := newDesk(t, url, token, 5, 1200*time.Millisecond)
	var tasks []store.Task
	for i := range 5 {
		task, _ := st.Add(store.Task{Source: d.src, Text: fmt.Sprintf("Make it %d", i+1), Machine: "desk"})
		tasks = append(tasks, task)
	}
	d.runs(t, st, tasks...)
	if d.most != 5 {
		t.Errorf("the desk ran at most %d tasks at once", d.most)
	}
	if slices.ContainsFunc(d.said, timedOut) {
		t.Errorf("an answer took longer than the desk waits:\n%s", strings.Join(d.said, "\n"))
	}
}

func TestATaskHandedTwiceStartsOneAgent(t *testing.T) {
	s, st, _, token := server(t)
	h := s.Handler()
	var claims atomic.Int32
	var first []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/worker/claim" {
			h.ServeHTTP(w, r)
			return
		}
		switch claims.Add(1) {
		case 1:
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			first = rec.Body.Bytes()
			w.Write(first)
		case 2:
			io.Copy(io.Discard, r.Body)
			w.Write(first)
		default:
			h.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	d := newDesk(t, srv.URL, token, 1, 10*time.Second)
	task, _ := st.Add(store.Task{Source: d.src, Text: "Make it", Machine: "desk"})
	d.runs(t, st, task)
	if !bytes.Contains(first, []byte(task.ID)) || claims.Load() < 2 {
		t.Errorf("the task was not handed twice: %d claims, the first got %s", claims.Load(), first)
	}
}

// A task its computer said it runs, and no longer does, is not handed again: it goes on as one cut there does, once,
// and waits for a person the next time.
func TestATaskItsComputerStartedIsNotHandedAgain(t *testing.T) {
	for name, says := range map[string]func(c Client, id string) error{
		"it asked for work running it": func(c Client, id string) error {
			got, err := c.Claim(context.Background(), Ask{Machine: "desk", Slots: 2, Running: []string{id}})
			if err == nil && len(got.Tasks)+len(got.Stop) != 0 {
				return fmt.Errorf("it got %+v", got)
			}
			return err
		},
		"it sent its report so far": func(c Client, id string) error {
			return Recorder{Client: c}.Progress(id, []byte(`{"Worktree":{"Dir":"/work/acme","Branch":"kamar/make-it"}}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, st, url, token := server(t)
			client := Client{Server: url, Token: token}
			task, _ := st.Add(store.Task{Source: "/src/acme", Text: "Make it", Machine: "desk"})
			for _, want := range []store.State{store.Queued, store.NeedsHuman} {
				if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 1 {
					t.Fatalf("claiming the task: %v %+v", err, got)
				}
				if err := says(client, task.ID); err != nil {
					t.Fatal(err)
				}
				if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 0 {
					t.Fatalf("the task it started was handed again: %v %+v", err, got)
				}
				if got, _ := st.Get(task.ID); got.State != store.Running {
					t.Fatalf("the task it started is %s before it lapses", got.State)
				}
				lapse(t, st)
				got, _ := st.Get(task.ID)
				if rs, _ := st.RepliesOf(task.ID); got.State != want || len(rs) != 1 {
					t.Fatalf("once it lapsed, the task is %s, want %s, and went on %d times", got.State, want, len(rs))
				}
			}
		})
	}
}

func TestARequestWhoseComputerLeftIsHandedNothingMore(t *testing.T) {
	for _, tc := range []struct {
		name   string
		handed int
	}{{"while its first task was readied", 1}, {"before it was handed any", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			s, st, _, token := server(t)
			ctx, leave := context.WithCancel(context.Background())
			defer leave()
			answered := make(chan struct{})
			left := func(ctx context.Context, seen <-chan struct{}) {
				leave()
				select {
				case <-seen:
				case <-ctx.Done():
				}
			}
			if tc.handed > 0 {
				s.NotesFor = func(ctx context.Context, _ store.Task) memory.Work { left(ctx, answered); return memory.Work{} }
			} else {
				s.Stale = func(ctx context.Context, _ store.Task) bool { left(ctx, nil); return false }
			}
			h := s.Handler()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(answered)
				h.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			for range 3 {
				st.Add(store.Task{Source: "/src/acme", Text: "Make it", Machine: "desk"})
			}
			if got, err := (Client{Server: srv.URL, Token: token}).Claim(ctx, Ask{Machine: "desk", Slots: 3}); err == nil {
				t.Fatalf("the computer that left got %+v", got)
			}
			<-answered
			tasks, _ := st.List(10)
			handed := len(slices.DeleteFunc(tasks, func(task store.Task) bool { return task.State != store.Running }))
			if handed != tc.handed {
				t.Errorf("the computer that left was handed %d tasks, want %d", handed, tc.handed)
			}
		})
	}
}

// A task whose lost answer the computer cannot take again, as it drains, waits in the queue for any that can.
func TestATaskItsComputerCanNoLongerTakeWaitsInTheQueue(t *testing.T) {
	_, st, url, token := server(t)
	client := Client{Server: url, Token: token}
	task, _ := st.Add(store.Task{Source: "/src/acme", Text: "Make it", Machine: store.AnyMachine})
	if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 1 {
		t.Fatalf("claiming the task: %v %+v", err, got)
	}
	if got, err := client.Claim(context.Background(), Ask{Machine: "desk", Capacity: 1, Draining: true}); err != nil || len(got.Tasks) != 0 {
		t.Fatalf("the desk that drains got %v %+v", err, got)
	}
	if got, _ := st.Get(task.ID); got.State != store.Queued || got.Machine != store.AnyMachine || got.RanOn != "" || !got.Started.IsZero() {
		t.Errorf("the task the desk never got is %+v", got)
	}
}
