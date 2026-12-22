package remote

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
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
	os.WriteFile(bin, []byte(`#!/bin/sh
IFS= read -r line
n=0
while [ ! -e "`+d.open+`" ] && [ $n -lt 400 ]; do sleep 0.05; n=$((n+1)); done
echo made > made.txt
echo '{"type":"system","subtype":"init","session_id":"s1"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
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
	for name, wait := range map[string]time.Duration{"the desk stops waiting": 0, "kamar answers before": 100 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			s, st, url, token := server(t)
			s.ReadyWait = wait
			var mu sync.Mutex
			readied := map[string]int{}
			s.NotesFor = func(_ context.Context, task store.Task) memory.Work {
				mu.Lock()
				readied[task.Text]++
				mu.Unlock()
				time.Sleep(1200 * time.Millisecond)
				return memory.Work{}
			}
			d := newDesk(t, url, token, 1, 400*time.Millisecond)
			first, _ := st.Add(store.Task{Source: d.src, Text: "Make it", Machine: "desk"})
			second, _ := st.Add(store.Task{Source: d.src, Text: "Make another", Machine: "desk"})
			d.runs(t, st, first, second)
			if readied["Make it"] != 1 || readied["Make another"] != 1 {
				t.Errorf("the tasks were readied %v times, want once each", readied)
			}
			if left := slices.ContainsFunc(d.said, timedOut); left != (wait == 0) {
				t.Errorf("the desk stopped waiting for an answer: %t\n%s", left, strings.Join(d.said, "\n"))
			}
		})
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
