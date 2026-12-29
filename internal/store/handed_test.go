package store

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
)

// asQueued is a task as it waits in the queue, without what only says who had it last.
func asQueued(t *testing.T, s *Store, id string) Task {
	t.Helper()
	got, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	got.Worker, got.Lease, got.Handed = "", time.Time{}, false
	return got
}

func TestATaskItsComputerNeverGotGoesBackAsItWas(t *testing.T) {
	for name, add := range map[string]func(s *Store) string{
		"a new one for any computer": func(s *Store) string {
			task, _ := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: AnyMachine})
			return task.ID
		},
		"one that goes on with what the user said": func(s *Store) string {
			task, _ := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: "laptop"})
			s.ClaimFor("laptop", "dev-laptop")
			s.Finish(task.ID, Waiting, json.RawMessage(`{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`), "")
			s.Answer(task.ID, "Use the \"blue\" one")
			return task.ID
		},
		"one its computer cut before its agent started": func(s *Store) string {
			task, _ := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: "laptop"})
			s.ClaimFor("laptop", "dev-laptop")
			s.Finish(task.ID, Cancelled, nil, reason.WorkerStopped.Text("name", "laptop"))
			return task.ID
		},
	} {
		for how, lose := range map[string]func(s *Store, laptop string) (int, error){
			"it asks again": func(s *Store, laptop string) (int, error) {
				ids, err := s.Unreceived(laptop, nil)
				return len(ids), err
			},
			"it went quiet": func(s *Store, _ string) (int, error) { return s.Lapse(-time.Second) },
		} {
			t.Run(name+", "+how, func(t *testing.T) {
				s, _ := open(t)
				laptop := computers(t, s, "laptop")["laptop"]
				id := add(s)
				was := asQueued(t, s, id)
				replies, _ := s.RepliesOf(id)
				if was.State != Queued {
					t.Fatalf("the task starts %s", was.State)
				}
				for range 3 {
					if got, ok, err := s.HandFor("laptop", laptop); err != nil || !ok || got.ID != id || !got.Handed {
						t.Fatalf("handing it = %+v %v %v", got, ok, err)
					}
					if n, err := lose(s, laptop); err != nil || n != 1 {
						t.Fatalf("losing it = %d %v", n, err)
					}
					if got := asQueued(t, s, id); !reflect.DeepEqual(got, was) {
						t.Fatalf("it went back as\n%+v, not as\n%+v", got, was)
					}
				}
				if now, _ := s.RepliesOf(id); len(now) != len(replies) {
					t.Errorf("it went on %d times, and had %d", len(now), len(replies))
				}
			})
		}
	}
}

func TestATaskHandedToAComputerThatWentQuietRunsOnWhereItIs(t *testing.T) {
	for _, tc := range []struct {
		name      string
		meanwhile func(s *Store, id string)
		runs      bool
	}{
		{"nobody touched it", func(*Store, string) {}, true},
		{"the user moved it", func(s *Store, id string) { s.ChangeMachine(id, "desk") }, false},
		{"the user cancelled it", func(s *Store, id string) { s.Cancel(id, Stop{By: StopByUser}) }, false},
		{"the user put it back in the backlog", func(s *Store, id string) { s.BackToBacklog(id) }, false},
		{"the user put it back in the backlog and started it again", func(s *Store, id string) {
			s.BackToBacklog(id)
			s.Begin(id, AnyMachine)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := open(t)
			laptop := computers(t, s, "laptop")["laptop"]
			task, _ := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: AnyMachine})
			handed, ok, err := s.HandFor("laptop", laptop)
			if err != nil || !ok {
				t.Fatal(ok, err)
			}
			if n, err := s.Lapse(-time.Second); err != nil || n != 1 {
				t.Fatalf("lapsing it = %d %v", n, err)
			}
			tc.meanwhile(s, task.ID)
			before, _ := s.Get(task.ID)
			stop, err := s.Renew(laptop, []string{task.ID})
			if err != nil || slices.Contains(stop, task.ID) == tc.runs {
				t.Fatalf("the computer back was told to stop %v, %v", stop, err)
			}
			got, _ := s.Get(task.ID)
			if !tc.runs {
				if got.State != before.State || got.Machine != before.Machine {
					t.Errorf("the task is %s on %q, and was %s on %q", got.State, got.Machine, before.State, before.Machine)
				}
				return
			}
			if got.State != Running || got.Machine != "laptop" || got.RanOn != "laptop" || !got.Started.Equal(handed.Started) || got.Handed {
				t.Errorf("the task runs on as %+v", got)
			}
			if ids, err := s.Unreceived(laptop, nil); err != nil || len(ids) != 0 {
				t.Errorf("the task the computer said it runs went back: %v %v", ids, err)
			}
		})
	}
}

func TestATaskSomebodyStopsBeforeItsComputerGotItIsNotHandedAgain(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: "laptop"})
	s.HandFor("laptop", "dev-laptop")
	s.Cancel(task.ID, Stop{By: StopByUser})
	if ids, err := s.Unreceived("dev-laptop", nil); err != nil || len(ids) != 0 {
		t.Errorf("it went back to the queue: %v %v", ids, err)
	}
	if n, err := s.Lapse(-time.Second); err != nil || n != 1 {
		t.Fatalf("lapsing it = %d %v", n, err)
	}
	if got, _ := s.Get(task.ID); got.State != Cancelled {
		t.Errorf("it is %s", got.State)
	}
}

// Reading every task with its report takes long: the lists are read apart from what hands the tasks out, and all else.
func TestTheListsOfTasksAreReadApartFromAllElse(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Add(Task{Source: "/src/acme", Text: "Make it", Machine: "desk"}); err != nil {
		t.Fatal(err)
	}
	busy, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	listed := make(chan int, 1)
	go func() {
		tasks, _ := s.List(10)
		listed <- len(tasks)
	}()
	select {
	case n := <-listed:
		if n != 1 {
			t.Errorf("%d tasks are listed, want the one just added", n)
		}
	case <-time.After(5 * time.Second):
		t.Error("the list of tasks waits for the connection all else uses")
	}
}
