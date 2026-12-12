package store

import (
	"database/sql"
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

// What an errors guard did before kamar kept the issue and the cause of each run still counts after the migration, and
// it looks for errors that come back from then on; other guards are left as they were.
func TestAnErrorsGuardOfBeforeKeepsWhatItDidAndLooksForRegressionsFromThen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateTo(db, 49); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO guards (id, name, kind, start_mode, created_at, updated_at) VALUES
			('errs', 'New error', 'errors', 'ask', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
			('ci', 'Main CI', 'ci', 'auto', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO guard_runs (guard, at, repo, key, outcome, subject, detail, who, url, task) VALUES
			('errs', '2026-01-02T00:00:00Z', 'api', 'error:prod:7', 'task', 'RateLimitError', '', 'prod', '', 't1'),
			('ci', '2026-01-02T00:00:00Z', 'api', 'ci:api:abc', 'task', 'tests', '', '', '', 't2')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	before := time.Now().Add(-time.Minute)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	run, ok, err := s.LastGuardRunOf("errs", "prod:7", "")
	if err != nil || !ok || run.Cause != CauseNew || run.Task != "t1" {
		t.Fatalf("the run of before: %+v, %v, %v", run, ok, err)
	}
	if runs, err := s.GuardRuns("ci", 10); err != nil || len(runs) != 1 || runs[0].Issue != "" || runs[0].Cause != "" {
		t.Fatalf("the CI guard's run: %+v, %v", runs, err)
	}
	if v, _, err := s.Flag("guard-watching:errs"); err != nil || !parse(v).After(before) {
		t.Fatalf("the errors guard looks for regressions since %q, %v", v, err)
	}
	if v, _, _ := s.Flag("guard-watching:ci"); v != "" {
		t.Fatalf("the CI guard got %q", v)
	}
}
