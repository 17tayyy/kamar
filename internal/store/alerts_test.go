package store

import (
	"path/filepath"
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
