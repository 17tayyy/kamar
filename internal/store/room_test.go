package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/disk"
)

func room(total, free float64) *disk.Space {
	return &disk.Space{Total: int64(total * (1 << 30)), Free: int64(free * (1 << 30))}
}

// measures has the computer called name say its disk, and says whether it has no room.
func measures(t *testing.T, s *Store, name string, d *disk.Space) bool {
	t.Helper()
	none, _, err := s.SetRoom(name, d)
	must(t, err)
	kept, err := s.NoRoomOn(name)
	must(t, err)
	if d == nil && kept != nil || d != nil && !d.Cleaning && (kept != nil) != none {
		t.Fatalf("%s measured %+v, and has no room: %v, but it is kept as %+v", name, d, none, kept)
	}
	return none
}

func roomAlerts(t *testing.T, s *Store) []Alert {
	t.Helper()
	all, err := s.Alerts()
	must(t, err)
	return slices.DeleteFunc(all, func(a Alert) bool { return a.Kind != AlertNoRoom })
}

func TestAComputerStopsUnderOneLimitAndGoesOnOverAnotherWithNoSwingBetween(t *testing.T) {
	for _, c := range []struct {
		name         string
		total        float64
		none, enough float64
	}{{"usual", 147, 8, 12}, {"small", 50, 3, 4.5}, {"huge", 4000, 8, 12}} {
		for _, machine := range []string{"desk", ServerMachine} {
			s, _ := open(t)
			computers(t, s, "desk")
			step := func(free float64, none bool) {
				t.Helper()
				if got := measures(t, s, machine, room(c.total, free)); got != none {
					t.Errorf("a %s disk on %s with %.2f GB has no room: %v", c.name, machine, free, got)
				}
			}
			between := (c.none + c.enough) / 2
			step(c.enough+0.1, false)
			step(between, false)
			step(c.none+0.01, false)
			step(c.none-0.01, true)
			first := roomAlerts(t, s)
			if len(first) != 1 || first[0].Disk == nil || first[0].Fix != "room" || first[0].Machine != machineOfKey(machine) {
				t.Fatalf("the alerts are %+v", first)
			}
			for range 3 {
				step(between, true)
				step(c.none-0.5, true)
				step(c.enough-0.01, true)
			}
			if now := roomAlerts(t, s); len(now) != 1 || now[0].Key != first[0].Key {
				t.Errorf("going up and down between the limits, the alert is %+v and was %+v", now, first)
			}
			step(c.enough+0.01, false)
			if now := roomAlerts(t, s); len(now) != 0 {
				t.Errorf("with room again, the alerts are %+v", now)
			}
			step(between, false)
			step(c.none-0.01, true)
			if now := roomAlerts(t, s); len(now) != 1 || now[0].Key == first[0].Key {
				t.Errorf("without room once more, the alert is %+v and was %+v", now, first)
			}
		}
	}
}

func TestWithNoRoomAComputerWaitsAndTheOthersTakeTheTasksOfAny(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	must(t, s.SetMachineOrder([]string{"desk", "laptop"}))
	own, _ := s.Add(Task{Source: "/src/demo", Text: "own", Machine: "desk"})
	one, _ := s.Add(Task{Source: "/src/demo", Text: "any", Machine: AnyMachine})
	measures(t, s, "desk", room(147, 5))
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Fatalf("with no room, the desk started %s", got)
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != one.ID {
		t.Errorf("the laptop took %q, not the task of any computer", got)
	}
	measures(t, s, "desk", room(147, 12.1))
	if got := claims(t, s, "desk", d["desk"]); got != own.ID {
		t.Errorf("with room again, the desk took %q, not its own task", got)
	}

	server, _ := s.Add(Task{Source: "/src/demo", Text: "the server's"})
	measures(t, s, ServerMachine, room(147, 5))
	if got, ok, err := s.Claim(); ok || err != nil {
		t.Errorf("with no room, the server took %s, %v", got.ID, err)
	}
	measures(t, s, ServerMachine, room(147, 13))
	if got, ok, err := s.Claim(); !ok || err != nil || got.ID != server.ID {
		t.Errorf("with room again, the server took %q, %v", got.ID, err)
	}
}

func TestThePauseOfTheUserAndTheRoomAreApartInBothOrders(t *testing.T) {
	for _, pausedFirst := range []bool{true, false} {
		s, _ := open(t)
		d := computers(t, s, "desk")
		own, _ := s.Add(Task{Source: "/src/demo", Text: "own", Machine: "desk"})
		does := []func(){func() { pauseOf(t, s, "desk", MachinePause{}) }, func() { measures(t, s, "desk", room(147, 5)) }}
		undoes := []func(){func() { measures(t, s, "desk", room(147, 60)) }, func() {
			_, err := s.ResumeMachine("desk")
			must(t, err)
		}}
		if !pausedFirst {
			slices.Reverse(does)
			slices.Reverse(undoes)
		}
		none := func(when string) {
			t.Helper()
			if got := claims(t, s, "desk", d["desk"]); got != "" {
				t.Fatalf("paused first %v, %s, the desk took %s", pausedFirst, when, got)
			}
		}
		does[0]()
		none("with one of the two")
		does[1]()
		none("with both")
		undoes[0]()
		none("with only one gone")
		_, paused, _ := s.MachinePaused("desk", time.Now())
		short, _ := s.NoRoomOn("desk")
		if paused != pausedFirst || (short != nil) == pausedFirst {
			t.Errorf("paused first %v, with only one gone it is paused %v and short of room %v", pausedFirst, paused, short != nil)
		}
		undoes[1]()
		if got := claims(t, s, "desk", d["desk"]); got != own.ID {
			t.Errorf("paused first %v, with both gone the desk took %q", pausedFirst, got)
		}
	}
}

func TestNoRoomOutlastsARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	s, err := Open(path)
	must(t, err)
	computers(t, s, "desk")
	measures(t, s, "desk", room(147, 5))
	measures(t, s, ServerMachine, room(200, 5))
	was := roomAlerts(t, s)
	must(t, s.Close())
	s, err = Open(path)
	must(t, err)
	defer s.Close()
	// Between the limits it goes on as it was, by what was kept.
	for _, name := range []string{"desk", ServerMachine} {
		if !measures(t, s, name, room(147, 10)) {
			t.Errorf("started again, %s has room with 10 GB", name)
		}
	}
	now := roomAlerts(t, s)
	keys := func(as []Alert) (out []string) {
		for _, a := range as {
			out = append(out, a.Key)
		}
		slices.Sort(out)
		return out
	}
	if len(now) != 2 || !slices.Equal(keys(now), keys(was)) {
		t.Errorf("started again, the alerts are %+v, and were %+v", now, was)
	}
}

func TestTheServerAndAWorkerOnOneDiskHaveOneAlert(t *testing.T) {
	on := func(id string, free float64) *disk.Space {
		d := room(147, free)
		d.ID = id
		return d
	}
	for _, order := range [][]string{{ServerMachine, "desk"}, {"desk", ServerMachine}} {
		s, _ := open(t)
		computers(t, s, "desk", "laptop")
		measures(t, s, order[0], on("a", 5))
		first := roomAlerts(t, s)
		measures(t, s, order[1], on("a", 5))
		both := roomAlerts(t, s)
		if len(first) != 1 || len(both) != 1 || both[0].Key != first[0].Key || both[0].Machine != "" || !slices.Equal(both[0].Also, []string{"desk"}) {
			t.Fatalf("on one disk, first %v, the alerts are %+v and then %+v", order, first, both)
		}
		// Neither the one that stops first nor a disk with another id, as after a restart of the computer, tells it anew.
		measures(t, s, order[0], on("a", 60))
		if now := roomAlerts(t, s); len(now) != 1 || now[0].Key != first[0].Key {
			t.Errorf("with one of the two short of room, the alerts are %+v", now)
		}
		measures(t, s, order[1], on("b", 5))
		measures(t, s, order[0], on("b", 5))
		if now := roomAlerts(t, s); len(now) != 1 || now[0].Key != first[0].Key {
			t.Errorf("with the disk under another id, the alerts are %+v", now)
		}
		measures(t, s, "laptop", on("c", 5))
		if now := roomAlerts(t, s); len(now) != 2 {
			t.Errorf("with another disk short of room, the alerts are %+v", now)
		}
	}
}

func TestTheAlertOfRoomGoesWithItsComputerButNotWhileItIsOff(t *testing.T) {
	for name, gone := range map[string]func(s *Store, device string) error{
		"removed": func(s *Store, device string) error { return s.RemoveDevice(device) },
		"renamed": func(s *Store, device string) error { return s.SetMachine(device, "attic", 1) },
		"silent": func(s *Store, device string) error {
			_, _, err := s.SetRoom("desk", nil)
			return err
		},
		"with a disk of room": func(s *Store, device string) error {
			_, _, err := s.SetRoom("desk", room(147, 12))
			return err
		},
	} {
		s, _ := open(t)
		d := computers(t, s, "desk", "laptop")
		measures(t, s, "desk", room(147, 5))
		if _, err := s.db.Exec(`UPDATE devices SET asked_at = ? WHERE machine = 'desk'`, stamp(time.Now().Add(-time.Hour))); err != nil {
			t.Fatal(err)
		}
		if as := roomAlerts(t, s); len(as) != 1 {
			t.Errorf("with the computer off, the alerts are %+v", as)
		}
		must(t, gone(s, d["desk"]))
		if as := roomAlerts(t, s); len(as) != 0 {
			t.Errorf("once %s, the alerts are %+v", name, as)
		}
	}
}

func TestWhileKamarCleansItGetsNothingAndNobodyIsTold(t *testing.T) {
	s, _ := open(t)
	computers(t, s, "desk")
	short := room(147, 5)
	short.Cleaning = true
	if none := measures(t, s, "desk", short); !none || len(roomAlerts(t, s)) != 0 {
		t.Errorf("while it cleans it has no room %v, and the alerts are %+v", none, roomAlerts(t, s))
	}
	if none := measures(t, s, "desk", room(147, 9)); none {
		t.Error("cleaned to 9 GB, it has no room")
	}
	if none := measures(t, s, "desk", room(147, 7)); !none || len(roomAlerts(t, s)) != 1 {
		t.Errorf("with too little after cleaning it has no room %v, and the alerts are %+v", none, roomAlerts(t, s))
	}
}

// fillDisk has the database refuse whatever changes the table, as on a disk with no room, until the returned one is called.
func fillDisk(t *testing.T, s *Store, table string) (free func()) {
	t.Helper()
	for _, q := range []string{`CREATE TABLE filler (b)`,
		`CREATE TRIGGER fill_i BEFORE INSERT ON ` + table + ` BEGIN INSERT INTO filler VALUES (zeroblob(4000000)); END`,
		`CREATE TRIGGER fill_u BEFORE UPDATE ON ` + table + ` BEGIN INSERT INTO filler VALUES (zeroblob(4000000)); END`,
		`PRAGMA max_page_count = 1`} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		if _, err := s.db.Exec(`PRAGMA max_page_count = 1000000`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWhatIsMeasuredCountsThoughTheDatabaseCannotKeepIt(t *testing.T) {
	s, path := open(t)
	computers(t, s, "desk")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "the server's"})
	free := fillDisk(t, s, "flags")
	none, changed, err := s.SetRoom(ServerMachine, room(147, 0))
	if !none || !changed || !IsFull(err) {
		t.Fatalf("on a full disk it has no room %v, changed %v: %v", none, changed, err)
	}
	if IsFull(errors.New("no such table")) {
		t.Error("any error is taken for a full disk")
	}
	if got, ok, _ := s.Claim(); ok {
		t.Errorf("the server took %s", got.ID)
	}
	if as := roomAlerts(t, s); len(as) != 1 {
		t.Errorf("the alerts are %+v", as)
	}
	free()
	was := roomAlerts(t, s)[0].Key
	if none, changed, err := s.SetRoom(ServerMachine, room(147, 0)); !none || changed || err != nil {
		t.Errorf("once it can be kept: %v, %v, %v", none, changed, err)
	}
	other, err := Open(path)
	must(t, err)
	defer other.Close()
	if as := roomAlerts(t, other); len(as) != 1 || as[0].Key != was {
		t.Errorf("what was kept since is %+v, not %s", as, was)
	}
	measures(t, s, ServerMachine, room(147, 60))
	if got, ok, err := s.Claim(); !ok || got.ID != task.ID || err != nil {
		t.Errorf("with room again, the server took %q, %v", got.ID, err)
	}
}
