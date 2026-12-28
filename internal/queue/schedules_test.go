package queue

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

func scheduler(t *testing.T) (*store.Store, *Schedules) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cfg := config.Config{Repos: []config.Repo{{Source: "/src", Base: "main", Gates: []string{"test=go test ./..."}}}, Strange: config.Strange{Zone: "UTC"}}
	return s, &Schedules{Store: s, Config: func() config.Config { return cfg }}
}

// schedule keeps a scheduled task of every day at 09:00 that came due at due.
func schedule(t *testing.T, s *store.Store, start store.Start, on bool, due time.Time) store.Schedule {
	t.Helper()
	sc, err := s.AddSchedule(store.Schedule{Name: "Weekly review", Source: "/src", Text: "Review production", Start: start, On: on, Next: due,
		When: config.When{Kind: config.WhenWeek, Days: config.Weekdays, At: "09:00"}})
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func schedPass(t *testing.T, sch *Schedules, at time.Time) {
	t.Helper()
	if err := sch.Pass(at); err != nil {
		t.Fatal(err)
	}
}

func runsOf(t *testing.T, s *store.Store, id string) []store.ScheduleRun {
	t.Helper()
	runs, err := s.ScheduleRuns(id, 100)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func TestScheduledTaskMakesItsTaskFirstInTheBacklogAndTheQueue(t *testing.T) {
	s, sch := scheduler(t)
	before := backlogTask(t, s, "older work", store.Auto)
	due := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	sc := schedule(t, s, store.Auto, true, due)
	schedPass(t, sch, due.Add(-time.Second))
	if runs := runsOf(t, s, sc.ID); len(runs) != 0 {
		t.Fatalf("it ran before its time: %+v", runs)
	}
	schedPass(t, sch, due)
	runs := runsOf(t, s, sc.ID)
	if len(runs) != 1 || runs[0].Task == "" || runs[0].By != store.ByTime {
		t.Fatalf("runs = %+v", runs)
	}
	made := stateOf(t, s, runs[0].Task)
	if made.Schedule != sc.ID || made.State != store.Backlog || made.Start != store.Auto || made.Text != "Review production" ||
		made.Base != "main" || len(made.Gates) != 1 || !made.WantsPR {
		t.Fatalf("the task it made: %+v", made)
	}
	backlog, err := s.Backlog()
	if err != nil {
		t.Fatal(err)
	}
	if len(backlog) != 2 || backlog[0].ID != made.ID {
		t.Fatalf("the backlog starts with %s, not with the scheduled task's", backlog[0].ID)
	}
	if got, _ := s.GetSchedule(sc.ID); !got.Next.Equal(due.Add(24 * time.Hour)) {
		t.Fatalf("it comes due next at %v", got.Next)
	}

	if err := s.Begin(before.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Begin(made.ID, ""); err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := s.Claim()
	if err != nil || !ok || claimed.ID != made.ID {
		t.Fatalf("the queue gave %s first, not the scheduled task's %s (%v)", claimed.ID, made.ID, err)
	}
}

func TestScheduledTaskMakesNoTaskWhileItsLastOneHasNotEnded(t *testing.T) {
	s, sch := scheduler(t)
	due := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	sc := schedule(t, s, store.Auto, true, due)
	schedPass(t, sch, due)
	first := runsOf(t, s, sc.ID)[0].Task
	if err := s.Begin(first, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(first); err != nil {
		t.Fatal(err)
	}

	schedPass(t, sch, due.Add(24*time.Hour))
	runs := runsOf(t, s, sc.ID)
	if len(runs) != 2 || runs[0].Task != "" || !strings.Contains(runs[0].Skipped, first) || !strings.Contains(runs[0].Skipped, "running") {
		t.Fatalf("with its task running it made %+v", runs[0])
	}
	if backlog, _ := s.Backlog(); len(backlog) != 0 {
		t.Fatalf("it made another task: %+v", backlog)
	}
	if _, err := Fire(s, sch.Config(), sc.ID, due.Add(25*time.Hour), store.ByHand); err != nil {
		t.Fatal(err)
	}
	if runs := runsOf(t, s, sc.ID); runs[0].Task != "" || runs[0].By != store.ByHand {
		t.Fatalf("run by hand with its task running it made %+v", runs[0])
	}

	if err := s.Finish(first, store.Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	schedPass(t, sch, due.Add(48*time.Hour))
	if runs := runsOf(t, s, sc.ID); runs[0].Task == "" || runs[0].Task == first {
		t.Fatalf("once its task ended it made %+v", runs[0])
	}
}

func TestScheduledTaskRunsOnceAfterTheServerWasOff(t *testing.T) {
	s, sch := scheduler(t)
	due := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	sc := schedule(t, s, store.Auto, true, due)
	back := due.Add(10*24*time.Hour + 3*time.Hour)
	schedPass(t, sch, back)
	schedPass(t, sch, back.Add(time.Minute))
	if runs := runsOf(t, s, sc.ID); len(runs) != 1 || runs[0].Task == "" {
		t.Fatalf("after ten days off it ran %d times: %+v", len(runs), runs)
	}
	got, _ := s.GetSchedule(sc.ID)
	if want := time.Date(2030, 3, 15, 9, 0, 0, 0, time.UTC); !got.Next.Equal(want) {
		t.Fatalf("it comes due next at %v, want %v", got.Next, want)
	}
}

func TestScheduledTaskThatIsOffDoesNotRun(t *testing.T) {
	s, sch := scheduler(t)
	due := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	sc := schedule(t, s, store.Auto, false, due)
	schedPass(t, sch, due.Add(72*time.Hour))
	if runs := runsOf(t, s, sc.ID); len(runs) != 0 {
		t.Fatalf("off, it ran: %+v", runs)
	}
	if backlog, _ := s.Backlog(); len(backlog) != 0 {
		t.Fatalf("off, it made %+v", backlog)
	}
}

func TestScheduledTaskThatAsksWaitsForTheOK(t *testing.T) {
	s, sch := scheduler(t)
	due := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	sc := schedule(t, s, store.Ask, true, due)
	schedPass(t, sch, due)
	id := runsOf(t, s, sc.ID)[0].Task
	asking, err := s.Asking()
	if err != nil || len(asking) != 1 || asking[0].ID != id {
		t.Fatalf("what waits for the OK: %+v, %v", asking, err)
	}

	set := config.Autostart{On: true, Manual: true}
	a := &Autostart{Store: s, Agents: 1, Pause: plan.Limits{FiveHour: 0.9, SevenDay: 0.9}, Settings: func() config.Autostart { return set }}
	for i := range 3 {
		look := pass(t, a, due.Add(time.Duration(i)*time.Minute))
		if look.Tasks[0].Waits != WaitsOK || look.Tasks[0].Now {
			t.Fatalf("the factory working alone took it: %+v", look.Tasks[0])
		}
	}
	if got := stateOf(t, s, id); got.State != store.Backlog {
		t.Fatalf("without the OK it is %s", got.State)
	}

	if err := s.Begin(id, ""); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, s, id); got.State != store.Queued {
		t.Fatalf("with the OK it is %s", got.State)
	}
	if asking, _ := s.Asking(); len(asking) != 0 {
		t.Fatalf("once started it still asks: %+v", asking)
	}
}

func TestScheduledTaskOfARepositoryGoneMakesNoTask(t *testing.T) {
	s, sch := scheduler(t)
	due := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	sc, err := s.AddSchedule(store.Schedule{Name: "gone", Source: "/elsewhere", Text: "x", On: true, Next: due,
		When: config.When{Kind: config.WhenEvery, Every: "1d"}})
	if err != nil {
		t.Fatal(err)
	}
	schedPass(t, sch, due)
	if runs := runsOf(t, s, sc.ID); len(runs) != 1 || runs[0].Task != "" || !strings.Contains(runs[0].Skipped, "no longer") {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestScheduledTaskOfReportMakesATaskWithoutGatesNorPullRequest(t *testing.T) {
	s, sch := scheduler(t)
	due := time.Date(2030, 3, 4, 9, 0, 0, 0, time.UTC)
	sc := schedule(t, s, store.Auto, true, due)
	if _, err := s.ChangeSchedule(sc.ID, func(sc *store.Schedule) error { sc.Report = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSchedule(sc.ID); !got.Report {
		t.Fatalf("the store forgot it is of report: %+v", got)
	}
	schedPass(t, sch, due)
	runs := runsOf(t, s, sc.ID)
	if len(runs) != 1 || runs[0].Task == "" {
		t.Fatalf("runs = %+v", runs)
	}
	made := stateOf(t, s, runs[0].Task)
	if !made.ReportOnly || made.WantsPR || len(made.Gates) != 0 || made.Schedule != sc.ID || made.Text != "Review production" {
		t.Fatalf("the task it made: %+v", made)
	}
}
