package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
)

func pauseOf(t *testing.T, s *Store, name string, p MachinePause) int {
	t.Helper()
	n, err := s.PauseMachine(name, p)
	must(t, err)
	return n
}

// ends has the computer that runs a task end it as stopped, with report.
func ends(t *testing.T, s *Store, id, report, why string) Task {
	t.Helper()
	must(t, s.Finish(id, Cancelled, json.RawMessage(report), why))
	got, err := s.Get(id)
	must(t, err)
	return got
}

func TestAPausedComputerStartsNothingAndTheOthersTakeTheTasksOfAny(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	must(t, s.SetMachineOrder([]string{"desk", "laptop"}))
	own, _ := s.Add(Task{Source: "/src/demo", Text: "own", Machine: "desk"})
	one, _ := s.Add(Task{Source: "/src/demo", Text: "any", Machine: AnyMachine})
	pauseOf(t, s, "desk", MachinePause{})
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Fatalf("paused, the desk started %s", got)
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != one.ID {
		t.Errorf("the laptop took %q, not the task of any computer", got)
	}
	if got, _ := s.Get(own.ID); got.State != Queued || got.Machine != "desk" {
		t.Errorf("the desk's own task is %s on %q", got.State, got.Machine)
	}
	if was, err := s.ResumeMachine("desk"); !was || err != nil {
		t.Errorf("ResumeMachine = %v, %v", was, err)
	}
	if got := claims(t, s, "desk", d["desk"]); got != own.ID {
		t.Errorf("resumed, the desk took %q, not its own task", got)
	}
}

func TestAPauseEndsByItselfAndOutlastsARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	s, err := Open(path)
	must(t, err)
	computers(t, s, "desk")
	now := time.Now()
	pauseOf(t, s, "desk", MachinePause{Until: now.Add(time.Hour), Stop: true})
	must(t, s.Close())
	s, err = Open(path)
	must(t, err)
	defer s.Close()
	for after, want := range map[time.Duration]bool{0: true, 59 * time.Minute: true, time.Hour + time.Second: false} {
		p, paused, err := s.MachinePaused("desk", now.Add(after))
		if err != nil || paused != want || paused && (!p.Stop || p.Since.IsZero()) {
			t.Errorf("after %s: %+v, %v, %v", after, p, paused, err)
		}
		places, err := s.Places(now.Add(after))
		must(t, err)
		if places[0].Name != "desk" || places[0].Paused != want {
			t.Errorf("after %s its place is %+v", after, places[0])
		}
	}
	if _, err := s.PauseMachine("desk", MachinePause{Until: now.Add(-time.Minute)}); err == nil {
		t.Error("a pause that is over already was taken")
	}
	if _, paused, _ := s.MachinePaused("desk", now); !paused {
		t.Error("a pause that was not taken ended the one there was")
	}
}

func TestAPauseLetsTheTasksEndOrStopsThemToGoOnInTheirSession(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	other, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: "laptop"})
	claims(t, s, "desk", d["desk"])
	claims(t, s, "laptop", d["laptop"])
	if n := pauseOf(t, s, "desk", MachinePause{}); n != 0 {
		t.Errorf("a pause that lets the tasks end stopped %d", n)
	}
	if asked, _ := s.StopAsked(task.ID); asked {
		t.Error("a pause that lets the tasks end asked one to stop")
	}
	if n := pauseOf(t, s, "desk", MachinePause{Stop: true}); n != 1 {
		t.Errorf("the pause stopped %d tasks", n)
	}
	if asked, _ := s.PauseAsked(task.ID); !asked {
		t.Error("the desk's task was not asked to stop for the pause")
	}
	if asked, _ := s.StopAsked(other.ID); asked {
		t.Error("the laptop's task was asked to stop")
	}
	report := `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`
	got := ends(t, s, task.ID, report, "its computer was paused")
	if got.State != Queued || got.Machine != "desk" || got.Reply != PausedBack || got.Stopped != nil || !got.StopAsked.IsZero() || !got.PausedInQueue() {
		t.Fatalf("the stopped task is %s on %q, told %q, stopped by %+v", got.State, got.Machine, got.Reply, got.Stopped)
	}
	if string(got.Report) != report {
		t.Errorf("its report is %s", got.Report)
	}
	if got := claims(t, s, "desk", d["desk"]); got != "" {
		t.Errorf("paused, the desk took %s", got)
	}
	s.ResumeMachine("desk")
	if got := claims(t, s, "desk", d["desk"]); got != task.ID {
		t.Errorf("resumed, the desk took %q", got)
	}
}

// The task was cut before in the round the pause stops, which spent the one time kamar has it go on by itself: it goes
// on all the same once the computer is resumed. Nor does the pause spend that time, or give it back.
func TestAPauseDoesNotSpendTheTimeACutTaskGoesOnByItself(t *testing.T) {
	r1 := `{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}`
	r2 := `{"Number":2,"Agent":{"SessionID":"s1"},"Told":` + quoted(ComputerBack) + `,"Cut":true}`
	r3 := `{"Number":3,"Agent":{"SessionID":"s1"},"Told":` + quoted(PausedBack) + `,"Cut":true}`
	rounds := func(rs ...string) string { return `{"Rounds":[` + strings.Join(rs, ",") + `]}` }
	stopped := reason.WorkerStopped.Text("name", "desk")
	run := func(t *testing.T, s *Store, device, id string, pause bool, report string) Task {
		t.Helper()
		if got := claims(t, s, "desk", device); got != id {
			t.Fatalf("the desk took %q", got)
		}
		must(t, s.Progress(id, json.RawMessage(report)))
		if !pause {
			return ends(t, s, id, report, stopped)
		}
		pauseOf(t, s, "desk", MachinePause{Stop: true})
		got := ends(t, s, id, report, "its computer was paused")
		s.ResumeMachine("desk")
		return got
	}
	t.Run("cut, then paused", func(t *testing.T) {
		s, _ := open(t)
		d := computers(t, s, "desk")
		task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
		if got := run(t, s, d["desk"], task.ID, false, rounds(r1)); got.State != Queued || got.Reply != ComputerBack {
			t.Fatalf("cut once: %s %q", got.State, got.Reply)
		}
		if got := run(t, s, d["desk"], task.ID, true, rounds(r1, r2)); got.State != Queued || got.Reply != PausedBack {
			t.Fatalf("paused in the round it was cut in: %s %q", got.State, got.Reply)
		}
		if got := run(t, s, d["desk"], task.ID, false, rounds(r1, r2, r3)); got.State != NeedsHuman {
			t.Errorf("cut again in that round, once resumed: %s %q", got.State, got.Reply)
		}
	})
	t.Run("paused, then cut", func(t *testing.T) {
		s, _ := open(t)
		d := computers(t, s, "desk")
		task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
		run(t, s, d["desk"], task.ID, true, rounds(r1))
		if got := run(t, s, d["desk"], task.ID, false, rounds(r1, strings.Replace(r2, quoted(ComputerBack), quoted(PausedBack), 1))); got.State != Queued || got.Reply != ComputerBack {
			t.Errorf("cut in the round the pause stopped: %s %q", got.State, got.Reply)
		}
	})
}

func TestAPauseAsksNobodyWhateverItsTaskHadDone(t *testing.T) {
	for name, c := range map[string]struct{ reply, report, told, kept string }{
		"nothing yet":            {"", "", "", ""},
		"only its worktree":      {"", `{"Worktree":{"Dir":"/w"}}`, "", ""},
		"no session in a round":  {"", `{"Rounds":[{"Number":1,"Cut":true}]}`, PausedBack, `{"Rounds":[{"Number":1,"Cut":true}]}`},
		"an answer never heard":  {"Say yes.", `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`, PausedBack + toldBefore + "Say yes.", `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`},
		"paused with one before": {PausedBack + toldBefore + "Say yes.", `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`, PausedBack + toldBefore + "Say yes.", `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`},
		"a new agent to start":   {"Go on there.", `{"Rounds":[{"Number":1}],"NewAgent":{"After":1}}`, "Go on there.", `{"Rounds":[{"Number":1}],"NewAgent":{"After":1}}`},
	} {
		t.Run(name, func(t *testing.T) {
			for _, how := range []string{"stopped", "quiet"} {
				s, _ := open(t)
				d := computers(t, s, "desk")
				task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
				if _, err := s.db.Exec(`UPDATE tasks SET reply = ?, report = ? WHERE id = ?`, c.reply, c.report, task.ID); err != nil {
					t.Fatal(err)
				}
				claims(t, s, "desk", d["desk"])
				pauseOf(t, s, "desk", MachinePause{Stop: true})
				if how == "quiet" {
					if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
						t.Fatalf("Lapse = %d, %v", n, err)
					}
				} else {
					must(t, s.Finish(task.ID, Cancelled, json.RawMessage(c.report), "its computer was paused"))
				}
				if got, _ := s.Get(task.ID); got.State != Queued || got.Machine != "desk" || got.Reply != c.told || string(got.Report) != c.kept {
					t.Errorf("%s: %s on %q, told %q, with %s", how, got.State, got.Machine, got.Reply, got.Report)
				}
			}
		})
	}
}

func TestWhatAPersonDoesWithAPausedTaskWins(t *testing.T) {
	report := `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	claims(t, s, "desk", d["desk"])
	pauseOf(t, s, "desk", MachinePause{Stop: true})
	if _, err := s.Cancel(task.ID, Stop{By: StopByUser}); err != nil {
		t.Fatal(err)
	}
	if got := ends(t, s, task.ID, report, "stopped on request"); got.State != Cancelled || got.Stopped == nil || got.Stopped.By != StopByUser {
		t.Errorf("cancelled as it stopped: %s by %+v", got.State, got.Stopped)
	}
	s.ResumeMachine("desk")

	moved, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: "desk"})
	claims(t, s, "desk", d["desk"])
	pauseOf(t, s, "desk", MachinePause{Stop: true})
	ends(t, s, moved.ID, report, "its computer was paused")
	if _, err := s.ChangeMachine(moved.ID, "laptop"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(moved.ID); got.Reply != MovedOn {
		t.Errorf("moved while its computer is paused, it is told %q", got.Reply)
	}
	if got := claims(t, s, "laptop", d["laptop"]); got != moved.ID {
		t.Errorf("the laptop took %q", got)
	}
}

func TestATaskThatStartsAsItsComputerIsPausedStopsToo(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk"})
	pauseOf(t, s, "desk", MachinePause{Stop: true})
	// It was taken with the places read just before the pause.
	if _, err := s.db.Exec(`UPDATE tasks SET state = 'running', worker = ? WHERE id = ?`, d["desk"], task.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.StopPaused("desk", time.Now()); n != 1 || err != nil {
		t.Errorf("StopPaused = %d, %v", n, err)
	}
}

func TestAPauseWhoseTimeIsOverIsForgottenOnceAndNoOther(t *testing.T) {
	s, _ := open(t)
	computers(t, s, "desk", "laptop", "shelf")
	pauseOf(t, s, "desk", MachinePause{Until: time.Now().Add(time.Hour)})
	pauseOf(t, s, "laptop", MachinePause{Until: time.Now().Add(3 * time.Hour)})
	pauseOf(t, s, "shelf", MachinePause{})
	before, _ := s.Version()
	if n, err := s.EndPauses(time.Now()); n != 0 || err != nil {
		t.Fatalf("with none over, EndPauses = %d, %v", n, err)
	}
	later := time.Now().Add(2 * time.Hour)
	if n, err := s.EndPauses(later); n != 1 || err != nil {
		t.Fatalf("EndPauses = %d, %v", n, err)
	}
	if after, _ := s.Version(); after == before {
		t.Error("the version stays the same")
	}
	if n, err := s.EndPauses(later); n != 0 || err != nil {
		t.Errorf("again, EndPauses = %d, %v", n, err)
	}
	for name, want := range map[string]bool{"desk": false, "laptop": true, "shelf": true} {
		if _, paused, err := s.MachinePaused(name, time.Now()); paused != want || err != nil {
			t.Errorf("%s is paused: %v, %v", name, paused, err)
		}
	}
}
