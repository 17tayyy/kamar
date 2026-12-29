package queue

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

func withFree(free float64) *disk.Space {
	return &disk.Space{Total: 147 << 30, Free: int64(free * (1 << 30))}
}

func setRoom(t *testing.T, s *store.Store, name string, free float64) {
	t.Helper()
	if _, _, err := s.SetRoom(name, withFree(free)); err != nil {
		t.Fatal(err)
	}
}

// working runs a worker over a task of the server until the test ends, and gives what it said, how it ended, and a wait
// for the task to be in a state.
func working(t *testing.T, w *Worker, task store.Task) (said func() string, done chan error, until func(store.State)) {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	w.Say = func(line string) { mu.Lock(); lines = append(lines, line); mu.Unlock() }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	done = make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	t.Cleanup(cancel)
	said = func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(lines, "\n") }
	return said, done, func(want store.State) {
		t.Helper()
		for ctx.Err() == nil {
			if got, _ := w.Exec.Store.Get(task.ID); got.State == want {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("the task is never %s; the worker said:\n%s", want, said())
	}
}

func waits(t *testing.T, said func() string, what string) {
	t.Helper()
	for range 500 {
		if strings.Contains(said(), what) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the worker never said %q:\n%s", what, said())
}

func TestTheServersQueueWaitsForRoomByWhatItMeasuresAndGoesOnAlone(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var free atomic.Int64
	free.Store(5)
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond, NoRoom: func() bool {
		none, _, _ := s.SetRoom(store.ServerMachine, withFree(float64(free.Load())))
		return none
	}}
	said, _, until := working(t, w, task)
	waits(t, said, "has no room")
	for _, gb := range []int64{9, 11} {
		free.Store(gb)
		time.Sleep(150 * time.Millisecond)
		if got, _ := s.Get(task.ID); got.State != store.Queued {
			t.Fatalf("with %d GB, between the limits, the task is %s", gb, got.State)
		}
	}
	free.Store(12)
	until(store.Done)
	if n := strings.Count(said(), "has no room"); n != 1 || !strings.Contains(said(), "has room again") {
		t.Errorf("the worker said:\n%s", said())
	}
}

func TestADiskThatFillsWhileAllAgentsWorkKeepsTheNextTask(t *testing.T) {
	var short atomic.Bool
	whileAllAgentsWork(t, func(s *store.Store, f factory.Factory) *Worker {
		return &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 2, Every: 20 * time.Millisecond, NoRoom: short.Load}
	}, "", func(*store.Store) { short.Store(true) }, func(*store.Store) { short.Store(false) })
}

// The database answers as on a full disk, though what is measured says there is room: the queue lives on.
func TestTheServersQueueOutlivesADatabaseWithNoRoom(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	exec := func(q string) {
		t.Helper()
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE filler (b)`)
	exec(`CREATE TRIGGER fill BEFORE UPDATE OF state ON tasks BEGIN INSERT INTO filler VALUES (zeroblob(4000000)); END`)
	exec(`PRAGMA max_page_count = 1`)
	if _, _, err := s.Claim(); !store.IsFull(err) {
		t.Fatalf("taking a task on a full disk ends in %v", err)
	}
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond}
	said, done, until := working(t, w, task)
	waits(t, said, "disk is full")
	select {
	case err := <-done:
		t.Fatalf("the queue ended: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	exec(`PRAGMA max_page_count = 1000000`)
	until(store.Done)
	if n := strings.Count(said(), "until kamar's database can be written"); n != 1 {
		t.Errorf("it said so %d times:\n%s", n, said())
	}
}

func TestTheQueueStartsOnceItsDatabaseHasRoom(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	for _, q := range []string{`CREATE TABLE filler (b)`,
		`CREATE TRIGGER fill BEFORE INSERT ON flags BEGIN INSERT INTO filler VALUES (zeroblob(4000000)); END`, `PRAGMA max_page_count = 1`} {
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	said, done, until := working(t, &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond}, task)
	waits(t, said, "waits for room")
	select {
	case err := <-done:
		t.Fatalf("the queue ended: %v", err)
	default:
	}
	if _, err := s.DB().Exec(`PRAGMA max_page_count = 1000000`); err != nil {
		t.Fatal(err)
	}
	until(store.Done)
}

func TestWhatStartsAloneDoesNotCountOnAComputerWithNoRoom(t *testing.T) {
	set := config.Autostart{On: true, Fallback: config.FallbackServer}
	s, a := autostart(t, &set)
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := s.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
	}
	ms, _ := s.Machines()
	now := ms[0].Seen.Add(time.Second)
	add := func(text, machine string) store.Task {
		task, err := s.Add(store.Task{Source: "/src", Text: text, State: store.Backlog, Start: store.Auto, Machine: machine, Placed: true})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	waitsFor := func(look Look, id, want string) {
		t.Helper()
		for _, o := range look.Tasks {
			if o.Task == id {
				if got := stateOf(t, s, id); got.State != store.Backlog || o.Waits != want || o.Now {
					t.Errorf("%s is %s and waits for %q, not %q", got.Text, got.State, o.Waits, want)
				}
				return
			}
		}
		t.Errorf("%s is not in the backlog", id)
	}
	setRoom(t, s, "desk", 5)
	setRoom(t, s, store.ServerMachine, 5)
	own, server := add("own", "desk"), add("server", "")
	look := pass(t, a, now)
	// It goes to no fallback, as one of a paused computer.
	waitsFor(look, own.ID, WaitsRoom)
	waitsFor(look, server.ID, WaitsRoom)
	// Nor is one with no room the fallback of another that is off.
	set.Fallback = "desk"
	gone := add("gone", "attic")
	waitsFor(pass(t, a, now), gone.ID, WaitsMachine)
	set.Fallback = config.FallbackServer
	if _, err := s.Cancel(gone.ID, store.Stop{By: store.StopByUser}); err != nil {
		t.Fatal(err)
	}

	// One of any computer goes to the one with room, and waits when none has it.
	anyone := add("any", store.AnyMachine)
	pass(t, a, now)
	if got := stateOf(t, s, anyone.ID); got.State != store.Queued {
		t.Errorf("a task of any computer, with the laptop free, is %s", got.State)
	}
	if _, err := s.Cancel(anyone.ID, store.Stop{By: store.StopByUser}); err != nil {
		t.Fatal(err)
	}
	setRoom(t, s, "laptop", 5)
	other := add("other", store.AnyMachine)
	waitsFor(pass(t, a, now), other.ID, WaitsRoom)

	setRoom(t, s, "desk", 12)
	setRoom(t, s, store.ServerMachine, 12)
	pass(t, a, now)
	for _, id := range []string{own.ID, server.ID} {
		if got := stateOf(t, s, id); got.State != store.Queued {
			t.Errorf("with room again, %s is %s", got.Text, got.State)
		}
	}
}

func TestWhatATaskOfAnyComputerWaitsForWithNoRoom(t *testing.T) {
	full := store.Place{Name: "desk", NoRoom: true, AnyToo: true}
	for name, c := range map[string]struct {
		places []store.Place
		want   string
	}{
		"room":                           {[]store.Place{full}, WaitsRoom},
		"room, the other paused":         {[]store.Place{full, {Name: "laptop", Paused: true, AnyToo: true}}, WaitsRoom},
		"room, the other off":            {[]store.Place{full, {Name: "laptop", AnyToo: true}}, WaitsRoom},
		"the one that updates":           {[]store.Place{full, {Name: "laptop", Updating: true, AnyToo: true}}, WaitsUpdate},
		"one that takes the repository":  {[]store.Place{{Name: "desk", NoRoom: true, AnyToo: true, Repos: []string{"/other"}}}, WaitsRepo},
		"the user, when paused and full": {[]store.Place{{Name: "desk", NoRoom: true, Paused: true, AnyToo: true}}, WaitsResume},
	} {
		if got := WaitsForAny(c.places, "/src", "", true); got != c.want {
			t.Errorf("%s: it waits for %q, not %q", name, got, c.want)
		}
	}
}
