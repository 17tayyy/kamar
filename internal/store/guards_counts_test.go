package store

import (
	"path/filepath"
	"testing"
	"time"
)

// A guard that looks every minute keeps a count of each issue at most every half hour, and forgets the old ones.
func TestAGuardKeepsACountOfEachIssueEveryHalfHour(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	for m := range 3 * 24 * 60 {
		if err := s.KeepGuardCounts("g", start.Add(time.Duration(m)*time.Minute), map[string]int{"prod:1": m, "prod:2": 7}); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM guard_counts WHERE guard = 'g'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	// 50 hours at two an hour, for each of two issues.
	if n < 190 || n > 210 {
		t.Fatalf("kept %d counts, want about 200", n)
	}
	end := start.Add(3*24*time.Hour - time.Minute)
	got, at, ok, err := s.GuardCountAt("g", "prod:1", end.Add(-time.Hour))
	if err != nil || !ok || end.Sub(at) > 2*time.Hour || got != int(at.Sub(start)/time.Minute) {
		t.Fatalf("the count an hour ago: %d at %v, %v %v", got, at, ok, err)
	}
}
