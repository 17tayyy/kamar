package store

import (
	"strings"
	"testing"
	"time"
)

func TestAGuardSaysWhatItNeeds(t *testing.T) {
	s, _ := open(t)
	stale := NewGuard(GuardStale)
	stale.Name, stale.Start, stale.Cap = "Stale", Auto, 5
	got, err := s.AddGuard(stale)
	if err != nil || got.Start != Notify || got.Cap != 0 || got.Days != DefaultStaleDays {
		t.Fatalf("a guard of stale pull requests only tells: %+v, %v", got, err)
	}
	errs := NewGuard(GuardErrors)
	errs.Name = "New error"
	if _, err := s.AddGuard(errs); err == nil || !strings.Contains(err.Error(), "error tracker") {
		t.Fatalf("without its tracker: %v", err)
	}
	errs.Source, errs.Repos = "prod", []string{"/a", "/b"}
	if _, err := s.AddGuard(errs); err == nil || !strings.Contains(err.Error(), "one repository") {
		t.Fatalf("with two repositories: %v", err)
	}
	ci := NewGuard(GuardCI)
	ci.Name, ci.Cap = "Red main", MaxGuardCap+1
	if _, err := s.AddGuard(ci); err == nil {
		t.Fatal("a cap past the most went in")
	}
	ci.Cap, ci.Repos = 0, []string{"/b", "/a", "/b"}
	if got, err = s.AddGuard(ci); err != nil || got.Cap != DefaultCICap || strings.Join(got.Repos, ",") != "/a,/b" {
		t.Fatalf("ci = %+v, %v", got, err)
	}
	if _, err := s.ChangeGuard(got.ID, func(g *Guard) error { g.Name, g.On = "Main", false; return nil }); err != nil {
		t.Fatal(err)
	}
	if back, err := s.GetGuard("main"); err != nil || back.On || back.ID != got.ID || !back.Watches("/a") || back.Watches("/c") {
		t.Fatalf("back = %+v, %v", back, err)
	}
}

func TestAGuardGoesOffOnceForEachThingAndKeepsToItsCap(t *testing.T) {
	s, _ := open(t)
	g, err := s.AddGuard(Guard{Name: "Red main", Kind: GuardCI, Start: Ask, Cap: 1, On: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	task := &Task{Source: "/a", Text: "Fix the CI of main"}
	first, fresh, err := s.FireGuard(g, GuardRun{At: now, Repo: "o/a", Key: "ci:1"}, task, now.Add(-24*time.Hour))
	if err != nil || !fresh || first.Outcome != GuardTask {
		t.Fatalf("first = %+v, %v, %v", first, fresh, err)
	}
	made, _ := s.Get(first.Task)
	if made.Guard != g.ID || made.Start != Ask || made.State != Backlog {
		t.Fatalf("its task = %+v", made)
	}
	if _, fresh, _ := s.FireGuard(g, GuardRun{At: now, Repo: "o/a", Key: "ci:1"}, task, now.Add(-24*time.Hour)); fresh {
		t.Fatal("the same thing went off twice")
	}
	if over, _, _ := s.FireGuard(g, GuardRun{At: now, Repo: "o/a", Key: "ci:2"}, task, now.Add(-24*time.Hour)); over.Outcome != GuardCapped || over.Task != "" {
		t.Fatalf("past the cap: %+v", over)
	}
	if other, _, _ := s.FireGuard(g, GuardRun{At: now, Repo: "o/b", Key: "ci:3"}, task, now.Add(-24*time.Hour)); other.Outcome != GuardTask {
		t.Fatalf("another repository has its own cap: %+v", other)
	}
	if err := s.DeleteGuard(g.ID); err != nil {
		t.Fatal(err)
	}
	if runs, _ := s.GuardRuns(g.ID, 10); len(runs) != 0 {
		t.Fatalf("its history stayed: %+v", runs)
	}
	if _, err := s.Get(first.Task); err != nil {
		t.Fatal("its tasks went with it")
	}
}
