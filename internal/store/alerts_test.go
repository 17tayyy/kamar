package store

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAnAlertIsKeptUntilItIsCleared(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	for i, key := range []string{"guard:a", "guard:b"} {
		if err := s.RaiseAlert(Alert{Key: key, Kind: AlertGuard, Ref: key[6:], Fix: "token", Why: "no", Times: 3, Since: at, At: at.Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.Alerts()
	if err != nil || len(all) != 2 || all[0].Key != "guard:b" || all[1].Fix != "token" {
		t.Fatalf("alerts = %+v, %v, want the newest first", all, err)
	}
	if cleared, err := s.ClearAlert("guard:b"); err != nil || !cleared {
		t.Fatal(cleared, err)
	}
	if cleared, _ := s.ClearAlert("guard:b"); cleared {
		t.Error("cleared twice")
	}
	if a, _ := s.AlertOf("guard:b"); a != nil {
		t.Fatalf("still there: %+v", a)
	}
	if all, _ := s.Alerts(); len(all) != 1 || all[0].Key != "guard:a" {
		t.Fatalf("alerts = %+v", all)
	}
}

// Only the computer itself tries again what kamar stopped on it: once it is none of the user's, or has another name, its
// alerts would stay for good.
func TestWhatAComputerStoppedGoesWithTheComputer(t *testing.T) {
	s, _ := open(t)
	at := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	raise := func() {
		t.Helper()
		for _, a := range []Alert{
			{Key: "setup:desk:/src/api", Kind: AlertSetup, Machine: "desk"},
			{Key: "plan_usage:desk:~/.claude", Kind: AlertPlanUsage, Machine: "desk"},
			{Key: "setup:laptop:/src/api", Kind: AlertSetup, Machine: "laptop"},
			{Key: "setup:server:/src/api", Kind: AlertSetup},
			{Key: "no_computer:acme/api#7", Kind: AlertNoComputer, Machine: "desk"},
		} {
			a.Since, a.At = at, at
			if err := s.RaiseAlert(a); err != nil {
				t.Fatal(err)
			}
		}
	}
	up := func() string {
		t.Helper()
		all, err := s.Alerts()
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, a := range all {
			keys = append(keys, a.Key)
		}
		slices.Sort(keys)
		return strings.Join(keys, " ")
	}
	const every = "no_computer:acme/api#7 plan_usage:desk:~/.claude setup:desk:/src/api setup:laptop:/src/api setup:server:/src/api"
	const without = "no_computer:acme/api#7 setup:laptop:/src/api setup:server:/src/api"
	pair := func(name string) string {
		t.Helper()
		d, _, err := s.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	desk := pair("desk")
	pair("laptop")

	raise()
	if err := s.SetMachine(desk, "desk", 2); err != nil || up() != every {
		t.Errorf("once it asked for work again: %v, %s", err, up())
	}
	// Another device takes the name, as when the computer connects again: it is still one of the user's.
	again := pair("desk")
	if err := s.RemoveDevice(desk); err != nil || up() != every {
		t.Errorf("once connected again: %v, %s", err, up())
	}
	if err := s.SetMachine(again, "tower", 1); err != nil || up() != without {
		t.Errorf("once renamed: %v, %s", err, up())
	}
	if err := s.SetMachine(again, "desk", 1); err != nil {
		t.Fatal(err)
	}
	raise()
	if err := s.RemoveDevice(again); err != nil || up() != without {
		t.Errorf("once removed: %v, %s", err, up())
	}
}

func TestAStreakIsDueAfterItsTimesAndItsTime(t *testing.T) {
	st := &Streak{Times: 3, For: time.Hour}
	at := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	for i, want := range []bool{false, false, false, true} {
		times, since, due := st.Fail("x", at.Add(time.Duration(i)*20*time.Minute))
		if times != i+1 || !since.Equal(at) || due != want {
			t.Fatalf("failure %d: %d, %s, %v", i+1, times, since, due)
		}
	}
	st.Clear("x")
	if times, _, due := st.Fail("x", at.Add(5*time.Hour)); times != 1 || due {
		t.Fatalf("after Clear: %d, %v", times, due)
	}
}
