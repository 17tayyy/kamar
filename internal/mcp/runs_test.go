package mcp

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheRunsOfScheduledTasksAndGuardsComeTogether(t *testing.T) {
	s, _ := world(t)
	var sc scheduleView
	callOK(t, s, "add_schedule", `{"name":"Weekly review","repo":"api","task":"Review production","when":"every","every":"1d","start":"ask"}`, &sc)
	g, err := s.Store.AddGuard(store.Guard{Name: "Red main", Kind: store.GuardCI, Start: store.Ask, Cap: 1, On: true})
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	task := func(sc store.Schedule) (store.Task, error) { return store.Task{Source: sc.Source, Text: sc.Text}, nil }
	fire := func(at time.Time) {
		t.Helper()
		if _, err := s.Store.FireSchedule(sc.ID, at, store.ByTime, task); err != nil {
			t.Fatal(err)
		}
	}
	tell := func(at time.Time, key string) {
		t.Helper()
		if _, _, err := s.Store.FireGuard(g, store.GuardRun{At: at, Key: key, Outcome: store.GuardTold, Subject: key}, nil, at); err != nil {
			t.Fatal(err)
		}
	}
	fire(day)
	tell(day.Add(time.Hour), "one")
	// These three come at the same second, which a page may end in the middle of.
	fire(day.Add(2 * time.Hour))
	tell(day.Add(2*time.Hour), "two")
	tell(day.Add(2*time.Hour), "three")

	says := func(runs []anyRunView) string {
		var out []string
		for _, r := range runs {
			switch {
			case r.Guard != nil:
				out = append(out, r.Name+" "+r.Guard.Subject)
			case r.Schedule.Task != "":
				out = append(out, r.Name+" "+r.Schedule.State)
			default:
				out = append(out, r.Name+" skipped")
			}
		}
		return strings.Join(out, ", ")
	}
	const want = "Red main three, Red main two, Weekly review skipped, Red main one, Weekly review backlog"
	var all []anyRunView
	callOK(t, s, "list_runs", `{}`, &all)
	if says(all) != want {
		t.Fatalf("list_runs = %s, want %s", says(all), want)
	}
	if all[0].ID != g.ID || all[0].Kind != store.GuardCI || all[0].Cap != 1 || all[2].ID != sc.ID || all[2].Schedule.Skipped == "" {
		t.Fatalf("list_runs = %+v", all)
	}
	if first := all[4].Schedule; first.Start != "ask" {
		t.Fatalf("its task waits for the user's OK, and the run says %+v", first)
	}
	for _, size := range []int{1, 2, 3} {
		var paged []anyRunView
		after := ""
		for range 10 {
			var page []anyRunView
			callOK(t, s, "list_runs", fmt.Sprintf(`{"limit":%d,"after":%q}`, size, after), &page)
			paged = append(paged, page...)
			if len(page) < size {
				break
			}
			after = page[len(page)-1].Cursor
		}
		if says(paged) != want {
			t.Errorf("by pages of %d = %s, want %s", size, says(paged), want)
		}
	}
	// With a project, only what its repositories' scheduled tasks and its guards did.
	s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "/code/shop", Project: "shop"})
		return nil
	})
	for project, want := range map[string]int{s.Config.Get().Repos[0].InProject(): 5, "shop": 3} {
		var runs []anyRunView
		callOK(t, s, "list_runs", fmt.Sprintf(`{"project":%q}`, project), &runs)
		if len(runs) != want {
			t.Errorf("the runs of %s = %s, want %d", project, says(runs), want)
		}
	}
	if text, failed := call(t, s, "list_runs", `{"after":"nope"}`); !failed || !strings.Contains(text, "cursor") {
		t.Errorf("a cursor that is none: %q", text)
	}
}
