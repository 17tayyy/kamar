package queue

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// TestNoTaskStartsWhileTheAccountCannotRunAny has the server's tasks wait, saying why once, while no run can go with
// their account, and go on by themselves once one can.
func TestNoTaskStartsWhileTheAccountCannotRunAny(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var said []string
	why := "claude -p no longer reads the subscription"
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond, Blocked: func() string { return why },
		Say: func(line string) { said = append(said, line) }}
	run := func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		now := time.Now()
		(&fakeClock{at: now, end: now.Add(300 * time.Millisecond), stop: cancel}).drive(w)
		if err := w.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if got, _ := s.Get(task.ID); got.State != store.Queued {
		t.Errorf("a task that cannot run was taken: %s", got.State)
	}
	if len(said) != 1 || !strings.Contains(said[0], why) {
		t.Errorf("the worker said: %q", said)
	}
	why = ""
	run()
	if got, _ := s.Get(task.ID); got.State == store.Queued {
		t.Error("the task still waits once its account can run it")
	}
}

// TestNoTaskStartsWhileKamarReadsTheAccount has the tasks wait, with no word, until kamar knows whether they can run.
func TestNoTaskStartsWhileKamarReadsTheAccount(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var said []string
	unsure := true
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond, Unsure: func() bool { return unsure },
		Say: func(line string) { said = append(said, line) }}
	run := func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		now := time.Now()
		(&fakeClock{at: now, end: now.Add(300 * time.Millisecond), stop: cancel}).drive(w)
		if err := w.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if got, _ := s.Get(task.ID); got.State != store.Queued || len(said) != 0 {
		t.Errorf("the task is %s, and the worker said %q", got.State, said)
	}
	unsure = false
	run()
	if got, _ := s.Get(task.ID); got.State == store.Queued {
		t.Error("the task still waits once kamar read the account")
	}
}

// TestTheLogOfATaskBackInTheQueueDoesNotAskForAHuman has a task end as nobody is signed in to Claude Code, with kamar
// putting it back in the queue as it ends, and with nobody doing so.
func TestTheLogOfATaskBackInTheQueueDoesNotAskForAHuman(t *testing.T) {
	for name, again := range map[string]bool{"back in the queue": true, "left to the user": false} {
		t.Run(name, func(t *testing.T) {
			s, f := setup(t, "echo hi > done.txt")
			f.Runner.Binary = filepath.Join(t.TempDir(), "claude")
			signedOut := "#!/bin/sh\nIFS= read -r line\n" + `echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in","num_turns":1}'` + "\n"
			if err := os.WriteFile(f.Runner.Binary, []byte(signedOut), 0o755); err != nil {
				t.Fatal(err)
			}
			s.Add(store.Task{Source: source(t), Text: "x"})
			task, ok, err := s.Claim()
			if err != nil || !ok {
				t.Fatalf("no task to run: %v", err)
			}
			var said []string
			w := &Worker{Say: func(line string) { said = append(said, line) }, Exec: Exec{Store: s, Factory: f, OnFinish: func(_ context.Context, id string) {
				if again {
					if err := s.GoOnFrom(id, store.SubscriptionBack, nil); err != nil {
						t.Error(err)
					}
				}
			}}}
			w.run(context.Background(), task)
			last := said[len(said)-1]
			if strings.Contains(last, "needs a human") == again || strings.Contains(last, "waits in the queue again") != again {
				t.Errorf("the worker said %q", said)
			}
		})
	}
}
