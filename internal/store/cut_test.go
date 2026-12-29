package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
)

// cutDecisionOf is the decision a cut task waits on, as its report keeps it.
func cutDecisionOf(t *testing.T, got Task) cutDecision {
	t.Helper()
	var r struct {
		NeedsHuman bool
		Question   string
		Decision   *cutDecision
	}
	if err := json.Unmarshal(got.Report, &r); err != nil || !r.NeedsHuman || r.Decision == nil || r.Question != "" {
		t.Fatalf("the task waits with no decision of kamar's: %s %v", got.Report, err)
	}
	return *r.Decision
}

func dos(d cutDecision) string {
	var do []string
	for _, o := range d.Options {
		do = append(do, o.Do)
	}
	return strings.Join(do, " ")
}

// The cloud takes the laptop back over and over, minutes apart, and each time kamar worker is stopped with the task
// in a new round: kamar has each of those rounds go on by itself, once, and a person decides when the round it had go
// on is cut too.
func TestATaskWhoseWorkerIsStoppedRoundAfterRoundGoesOnOnceARound(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/code/api", Text: "Cut", Machine: "laptop"})
	stopped := reason.WorkerStopped.Text("name", "laptop")
	// run is a run of the task on the laptop that sends the reports so far and is cut with the last of them.
	run := func(reports ...string) Task {
		t.Helper()
		got, ok, err := s.ClaimFor("laptop", "dev-laptop")
		if err != nil || !ok || got.ID != task.ID {
			t.Fatalf("the laptop claimed %+v, %v, %v", got, ok, err)
		}
		for _, r := range reports[:len(reports)-1] {
			if err := s.Progress(task.ID, json.RawMessage(r)); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Finish(task.ID, Cancelled, json.RawMessage(reports[len(reports)-1]), stopped); err != nil {
			t.Fatal(err)
		}
		after, _ := s.Get(task.ID)
		return after
	}
	rounds := func(rs ...string) string {
		return `{"Worktree":{"Dir":"/w/x"},"Rounds":[` + strings.Join(rs, ",") + `]}`
	}
	back := `"Told":"` + ComputerBack + `"`
	r1 := `{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}`
	if got := run(rounds(r1)); got.State != Queued || got.Reply != ComputerBack || got.Error != "" || got.Machine != "laptop" ||
		!strings.Contains(string(got.Report), `"KamarWentOn":1`) {
		t.Fatalf("stopped once: %s %q %q %s", got.State, got.Reply, got.Error, got.Report)
	}
	// The round kamar had go on ends, and the next one is cut minutes later: that one goes on too. The mark of the round
	// kamar had go on stays while its run goes on.
	r2 := `{"Number":2,"Agent":{"SessionID":"s1"},` + back + `}`
	r3 := `{"Number":3,"Agent":{"SessionID":"s1"},"Cut":true}`
	got, ok, err := s.ClaimFor("laptop", "dev-laptop")
	if err != nil || !ok {
		t.Fatalf("the laptop claimed %+v, %v, %v", got, ok, err)
	}
	if err := s.Progress(task.ID, json.RawMessage(rounds(r1, `{"Number":2,"Agent":{"SessionID":"s1"},`+back+`,"Cut":true}`))); err != nil {
		t.Fatal(err)
	}
	if now, _ := s.Get(task.ID); !strings.Contains(string(now.Report), `"KamarWentOn":1`) {
		t.Fatalf("the run kamar had go on lost its mark: %s", now.Report)
	}
	if err := s.Finish(task.ID, Cancelled, json.RawMessage(rounds(r1, r2, r3)), stopped); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != Queued || got.Reply != ComputerBack || !strings.Contains(string(got.Report), `"KamarWentOn":3`) {
		t.Fatalf("stopped in a new round: %s %q %s", got.State, got.Reply, got.Report)
	}
	// Stopped again in the round kamar had go on: a person decides, with going on there recommended.
	r4 := `{"Number":4,"Agent":{"SessionID":"s1"},` + back + `,"Cut":true}`
	got = run(rounds(r1, r2, r3, r4))
	if got.State != NeedsHuman || got.Error != stopped || got.Reply != "" || strings.Contains(string(got.Report), "KamarWentOn") {
		t.Fatalf("stopped again in the round that went on: %s %q %q %s", got.State, got.Error, got.Reply, got.Report)
	}
	d := cutDecisionOf(t, got)
	if dos(d) != "go_on look cancel" || d.Recommended != 1 || d.Options[0].Say != CutGoOn || !strings.Contains(d.Options[0].Effect, "laptop") ||
		!strings.HasPrefix(d.Context, reason.Words(stopped, false, nil)+". ") {
		t.Errorf("the decision of the task stopped twice in a round: %+v", d)
	}
	// The person has it go on there, and the laptop is stopped once more in that round: kamar has it go on again.
	chose := "The user chose: " + d.Options[0].Label + "\n\n" + CutGoOn
	if err := s.Answer(task.ID, chose); err != nil {
		t.Fatal(err)
	}
	r5 := `{"Number":5,"Agent":{"SessionID":"s1"},"Told":` + quoted(chose) + `,"Cut":true}`
	if got := run(rounds(r1, r2, r3, r4, r5)); got.State != Queued || got.Reply != ComputerBack {
		t.Fatalf("stopped in the round a person had go on: %s %q", got.State, got.Reply)
	}
	// Each to the round after those the task had then, for the metrics to tell which round heard which.
	if by := repliesOf(t, s, task.ID); by != "kamar after running to round 2, kamar after running to round 4, user after needs_human to round 5, "+
		"kamar after running to round 6" {
		t.Errorf("kamar's going on was kept as %v", by)
	}
}

// cutOn has the laptop run task, which sends report, if any, and be cut with it: how says whether kamar worker was
// stopped there or the laptop went quiet. It returns the task then, and what its error starts with if it waits.
func cutOn(t *testing.T, s *Store, task Task, how, report string) (got Task, why string) {
	t.Helper()
	if got, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok || got.ID != task.ID {
		t.Fatalf("the laptop claimed %+v, %v, %v", got, ok, err)
	}
	if report != "" {
		must(t, s.Progress(task.ID, json.RawMessage(report)))
	}
	why = reason.WorkerStopped.Text("name", "laptop")
	if how == "stopped" {
		must(t, s.Finish(task.ID, Cancelled, json.RawMessage(report), why))
	} else {
		if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
		why = "the computer running it, laptop, stopped answering at "
	}
	got, err := s.Get(task.ID)
	must(t, err)
	return got, why
}

// repliesOf are the times a task went on, as "by after to round".
func repliesOf(t *testing.T, s *Store, id string) string {
	t.Helper()
	replies, err := s.RepliesOf(id)
	must(t, err)
	var by []string
	for _, r := range replies {
		by = append(by, fmt.Sprintf("%s after %s to round %d", r.By, r.After, r.Round))
	}
	return strings.Join(by, ", ")
}

// A new task cut before its agent started did nothing: it goes back to the queue on its computer, to start as a new one
// would, whether kamar worker was stopped or its computer stopped answering.
func TestANewTaskCutBeforeItsAgentStartedStartsAnew(t *testing.T) {
	for _, how := range []string{"stopped", "quiet"} {
		for _, tc := range []struct {
			name, report string
			plan         bool
		}{
			{"making its worktree", `{"Machine":"laptop","Worktree":{"Dir":""}}`, false},
			{"setting its worktree up", `{"Machine":"laptop","Worktree":{"Dir":"/w/early"}}`, false},
			{"planning", `{"Machine":"laptop","Worktree":{"Dir":"/w/early"},"Plan":{"issue":"Do it","verdict":"","agent":{"SessionID":"p1"}}}`, true},
			{"before it said anything", "", false},
		} {
			if tc.report == "" && how == "stopped" {
				// A run that is stopped says how it went.
				continue
			}
			t.Run(how+" "+tc.name, func(t *testing.T) {
				s, _ := open(t)
				task, _ := s.Add(Task{Source: "/code/api", Text: "Cut early", Machine: "laptop", Plan: tc.plan})
				got, _ := cutOn(t, s, task, how, tc.report)
				if got.State != Queued || got.Machine != "laptop" || len(got.Report) != 0 || got.Reply != "" || got.Error != "" || got.Stopped != nil || !got.Finished.IsZero() {
					t.Fatalf("cut before its agent started: %s on %q %q %q %+v %s", got.State, got.Machine, got.Reply, got.Error, got.Stopped, got.Report)
				}
				if by := repliesOf(t, s, task.ID); by != "kamar after running to round 1" {
					t.Errorf("kamar's starting it anew was kept as %q", by)
				}
				if other, ok, err := s.ClaimFor("desk", "dev-desk"); ok || err != nil {
					t.Errorf("the desk claimed the laptop's task: %+v, %v", other, err)
				}
				if again, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok || again.ID != task.ID || len(again.Report) != 0 || again.Reply != "" {
					t.Errorf("the laptop back on claimed %+v, %v, %v", again, ok, err)
				}
			})
		}
	}
}

// A task the user moved while it planned, cut as it plans again on its new computer, starts anew there: what kamar told
// it of the move is nothing a person said.
func TestATaskMovedAsItPlannedStartsAnewWhereItWasMoved(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "desk", Plan: true})
	claims(t, s, "desk", d["desk"])
	planning := `{"Machine":"desk","Worktree":{"Dir":"/w/desk"},"Plan":{"issue":"one"}}`
	must(t, s.Progress(task.ID, json.RawMessage(planning)))
	if _, err := s.ChangeMachine(task.ID, "laptop"); err != nil {
		t.Fatal(err)
	}
	must(t, s.Finish(task.ID, Cancelled, json.RawMessage(planning), "stopped on request"))
	if got, _ := s.Get(task.ID); got.State != Queued || got.Reply != MovedOn {
		t.Fatalf("moved as it planned, it is %s, told %q", got.State, got.Reply)
	}
	got, _ := cutOn(t, s, task, "stopped", `{"Machine":"laptop","Worktree":{"Dir":"/w/laptop"},"Plan":{"issue":"one"}}`)
	if got.State != Queued || got.Machine != "laptop" || len(got.Report) != 0 || got.Reply != "" {
		t.Errorf("cut as it planned there, it is %s on %q, told %q: %s", got.State, got.Machine, got.Reply, got.Report)
	}
}

// A task that waited for a secret before anything ran is as new once the user stored it: what kamar told it of the
// secret is nothing a person said.
func TestATaskThatWaitedForASecretStartsAnew(t *testing.T) {
	for _, how := range []string{"stopped", "quiet"} {
		s, _ := open(t)
		task, _ := s.Add(Task{Source: "/code/api", Text: "Use the key", Machine: "laptop"})
		if _, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok {
			t.Fatalf("the laptop claimed nothing: %v", err)
		}
		must(t, s.Finish(task.ID, Waiting, json.RawMessage(`{"Machine":"laptop","Question":"It needs API_KEY","Secret":"API_KEY"}`), ""))
		must(t, s.Answer(task.ID, SecretStored+"API_KEY. Go on with the task."))
		got, _ := cutOn(t, s, task, how, `{"Machine":"laptop","Worktree":{"Dir":"/w/x"}}`)
		if got.State != Queued || len(got.Report) != 0 || got.Reply != "" {
			t.Errorf("%s once it had its secret, it is %s, told %q: %s", how, got.State, got.Reply, got.Report)
		}
		if got, _ := cutOn(t, s, task, how, `{"Machine":"laptop","Worktree":{"Dir":"/w/x"}}`); got.State != NeedsHuman {
			t.Errorf("%s again, it is %s", how, got.State)
		}
	}
}

// A run whose computer stopped answering goes on there when that computer answers again and still runs it, though kamar
// had queued its task to start anew: the task never did, so that it may the next time.
func TestARunThatWentOnWhileItsComputerWasQuietRunsOn(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	early := `{"Machine":"laptop","Worktree":{"Dir":"/w/early"}}`
	quiet := func(text string) Task {
		t.Helper()
		task, _ := s.Add(Task{Source: "/src/demo", Text: text, Machine: "laptop"})
		claims(t, s, "laptop", d["laptop"])
		must(t, s.Progress(task.ID, json.RawMessage(early)))
		return task
	}
	lapse := func(id string) {
		t.Helper()
		if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
		if got, _ := s.Get(id); got.State != Queued || len(got.Report) != 0 {
			t.Fatalf("its computer quiet, it is %s with %s", got.State, got.Report)
		}
	}
	renewed := func(worker, id string) bool {
		t.Helper()
		stop, err := s.Renew(worker, []string{id})
		must(t, err)
		return len(stop) == 0
	}

	task := quiet("one")
	// Its run took a minute until the laptop went quiet.
	began := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	_, err := s.db.Exec(`UPDATE tasks SET started_at = ? WHERE id = ?`, stamp(began), task.ID)
	must(t, err)
	lapse(task.ID)
	if renewed(d["desk"], task.ID) {
		t.Error("the desk runs on the laptop's task")
	}
	if !renewed(d["laptop"], task.ID) {
		t.Error("the laptop is told to stop the run that went on")
	}
	got, _ := s.Get(task.ID)
	if got.State != Running || got.Machine != "laptop" || got.Worker != d["laptop"] || repliesOf(t, s, task.ID) != "" {
		t.Fatalf("the run that went on is %s on %q, with replies %q", got.State, got.Machine, repliesOf(t, s, task.ID))
	}
	lapse(task.ID)
	if !renewed(d["laptop"], task.ID) {
		t.Error("the laptop, quiet twice, is told to stop the run that went on")
	}
	must(t, s.Finish(task.ID, Done, json.RawMessage(`{"Machine":"laptop","Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`), ""))
	if got, _ = s.Get(task.ID); got.State != Done || !got.Started.Equal(began) || got.Worked < time.Minute || got.Worked > 90*time.Second {
		t.Errorf("it ended %s after %s at work, started at %s, not %s", got.State, got.Worked, got.Started, began)
	}

	// The user left it to any computer while it ran: it runs on where it is, and its next round may run elsewhere.
	left := quiet("two")
	if _, err := s.ChangeMachine(left.ID, AnyMachine); err != nil {
		t.Fatal(err)
	}
	lapse(left.ID)
	if !renewed(d["laptop"], left.ID) {
		t.Error("the laptop is told to stop the run of a task left to any computer")
	}
	if got, _ := s.Get(left.ID); got.State != Running || got.Machine != "laptop" || got.Next != AnyMachine {
		t.Errorf("left to any computer, it is %s on %q, next on %q", got.State, got.Machine, got.Next)
	}
	must(t, s.Finish(left.ID, Done, json.RawMessage(early), ""))

	// Not once the user moved it, somebody cancelled it, or its run said it was stopped.
	moved := quiet("three")
	lapse(moved.ID)
	if _, err := s.ChangeMachine(moved.ID, "desk"); err != nil {
		t.Fatal(err)
	}
	cancelled := quiet("four")
	lapse(cancelled.ID)
	if _, err := s.Cancel(cancelled.ID, Stop{By: ByUser}); err != nil {
		t.Fatal(err)
	}
	stopped := quiet("five")
	must(t, s.Finish(stopped.ID, Cancelled, json.RawMessage(early), reason.WorkerStopped.Text("name", "laptop")))
	for id, want := range map[string]State{moved.ID: Queued, cancelled.ID: Cancelled, stopped.ID: Queued} {
		if renewed(d["laptop"], id) {
			t.Errorf("the laptop is not told to stop the run of a %s task", want)
		}
		if got, _ := s.Get(id); got.State != want {
			t.Errorf("the task that was %s is %s", want, got.State)
		}
	}
}

// A guard that adds another error to its task, queued to start anew, has it start so, with the whole text: the run that
// went on while its computer was quiet does not know of that error, and is told to stop.
func TestATaskAGuardAddsToWhileItsComputerIsQuietStartsAnew(t *testing.T) {
	for how, add := range map[string]func(s *Store, id string) (bool, error){
		"rewritten": func(s *Store, id string) (bool, error) { return s.SetGuardTaskText(id, "Fix A", "Fix A and B") },
		"added to":  func(s *Store, id string) (bool, error) { return s.AddToGuardTask(id, " and B") },
	} {
		t.Run(how, func(t *testing.T) {
			s, _ := open(t)
			d := computers(t, s, "laptop")
			task, _ := s.Add(Task{Source: "/src/demo", Text: "Fix A", Machine: "laptop", Guard: "errors"})
			claims(t, s, "laptop", d["laptop"])
			if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
				t.Fatalf("Lapse = %d, %v", n, err)
			}
			if ok, err := add(s, task.ID); !ok || err != nil {
				t.Fatalf("adding to the queued task: %v, %v", ok, err)
			}
			stop, err := s.Renew(d["laptop"], []string{task.ID})
			must(t, err)
			if got, _ := s.Get(task.ID); len(stop) != 1 || got.State != Queued {
				t.Fatalf("the run that does not know of B goes on: told to stop %v, the task is %s", stop, got.State)
			}
			claims(t, s, "laptop", d["laptop"])
			if got, _ := s.Get(task.ID); got.State != Running || got.Text != "Fix A and B" {
				t.Errorf("it starts anew %s, asked %q", got.State, got.Text)
			}
		})
	}
}

// A task that starts anew after a cut and gets its agent started goes on in its session when it is cut again.
func TestATaskThatStartedAnewGoesOnInItsSessionOnceItHasOne(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/code/api", Text: "Cut early", Machine: "laptop"})
	cutOn(t, s, task, "stopped", `{"Worktree":{"Dir":"/w/early"}}`)
	got, _ := cutOn(t, s, task, "stopped", `{"Worktree":{"Dir":"/w/early"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`)
	if got.State != Queued || got.Reply != ComputerBack || !strings.Contains(string(got.Report), `"KamarWentOn":1`) {
		t.Fatalf("cut once its agent started: %s %q %s", got.State, got.Reply, got.Report)
	}
	if by := repliesOf(t, s, task.ID); by != "kamar after running to round 1, kamar after running to round 2" {
		t.Errorf("kamar's going on was kept as %q", by)
	}
}

// A task cut before its agent started that has something to lose by starting anew waits for a person, as it is.
func TestATaskCutWithNoSessionThatIsNotNewWaitsForAPerson(t *testing.T) {
	worktree := `"Worktree":{"Dir":"/w/x"}`
	for _, how := range []string{"stopped", "quiet"} {
		for _, tc := range []struct {
			name, report string
			// before is how its run before ended, waiting, and answer what the user said to it.
			before, answer string
			ranOn          string
		}{
			{name: "with a round of an agent that left no session", report: `{` + worktree + `,"Rounds":[{"Number":1,"Cut":true}]}`},
			{name: "with the rounds of another agent", report: `{` + worktree + `,"NewAgent":{"After":1},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`},
			{name: "with a new agent and no rounds", report: `{` + worktree + `,"NewAgent":{"After":0}}`},
			{name: "with its worktree gone", report: `{` + worktree + `,"Lost":"its worktree, /w/x, is gone"}`},
			{name: "with its work on another computer", report: `{` + worktree + `}`, ranOn: "desk"},
			{name: "with its task made by its planner", report: `{` + worktree + `,"Plan":{"verdict":"ready","text":"Do it"}}`},
			{name: "with an answer its planner never heard", report: `{` + worktree + `,"Plan":{"verdict":"unclear"}}`,
				before: `{` + worktree + `,"Plan":{"verdict":"unclear"},"Question":"Which?"}`, answer: "The second one."},
			{name: "with an answer its planner heard before it waited for a secret", report: `{` + worktree + `,"Plan":{"verdict":"","answers":["The second one."]}}`,
				before: `{` + worktree + `,"Plan":{"verdict":"unclear","answers":["The second one."]},"Question":"It needs API_KEY","Secret":"API_KEY"}`,
				answer: SecretStored + "API_KEY."},
		} {
			t.Run(how+" "+tc.name, func(t *testing.T) {
				s, _ := open(t)
				task, _ := s.Add(Task{Source: "/code/api", Text: "Cut", Machine: "laptop"})
				if tc.before != "" {
					if _, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok {
						t.Fatalf("the laptop claimed nothing: %v", err)
					}
					must(t, s.Finish(task.ID, Waiting, json.RawMessage(tc.before), ""))
					must(t, s.Answer(task.ID, tc.answer))
				}
				if tc.ranOn != "" {
					_, err := s.db.Exec(`UPDATE tasks SET ran_on = ? WHERE id = ?`, tc.ranOn, task.ID)
					must(t, err)
				}
				had := repliesOf(t, s, task.ID)
				got, why := cutOn(t, s, task, how, tc.report)
				if got.State != NeedsHuman || !strings.HasPrefix(got.Error, why) || !strings.Contains(string(got.Report), worktree) {
					t.Fatalf("the cut task is %s, %q, told %q: %s", got.State, got.Error, got.Reply, got.Report)
				}
				if d := cutDecisionOf(t, got); dos(d) != "look cancel" || !strings.Contains(d.Context, tc.answer) {
					t.Errorf("it waits on %+v", d)
				}
				if by := repliesOf(t, s, task.ID); by != had {
					t.Errorf("kamar had it go on: %q", by)
				}
			})
		}
	}
}

// A run stopped before it read what the task had says nothing of its rounds: the task does not lose them by starting
// anew.
func TestATaskWithRoundsDoesNotStartAnewForARunThatSaidNothingOfThem(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/code/api", Text: "Cut", Machine: "laptop"})
	cutOn(t, s, task, "stopped", `{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`)
	if _, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok {
		t.Fatalf("the laptop claimed nothing: %v", err)
	}
	must(t, s.Finish(task.ID, Cancelled, json.RawMessage(`{"Machine":"laptop"}`), reason.WorkerStopped.Text("name", "laptop")))
	if got, _ := s.Get(task.ID); got.State != NeedsHuman {
		t.Errorf("the task with a round is %s, told %q: %s", got.State, got.Reply, got.Report)
	}
}

// A task cut again before its agent started, which kamar had start anew once, waits for a person, who looks at it or
// cancels it: its computer may go off each time it prepares it.
func TestATaskCutTwiceBeforeItsAgentStartedWaitsForAPerson(t *testing.T) {
	s, _ := open(t)
	for _, how := range []string{"stopped", "quiet"} {
		task, _ := s.Add(Task{Source: "/code/api", Text: "Cut early", Machine: "laptop"})
		if got, _ := cutOn(t, s, task, how, `{"Worktree":{"Dir":"/w/early"}}`); got.State != Queued {
			t.Fatalf("%s once before its agent started, it is %s", how, got.State)
		}
		got, why := cutOn(t, s, task, how, `{"Worktree":{"Dir":"/w/early"}}`)
		if got.State != NeedsHuman || !strings.HasPrefix(got.Error, why) || got.Reply != "" || !strings.Contains(string(got.Report), `"Dir":"/w/early"`) {
			t.Fatalf("%s before its agent started: %s %q %q %s", how, got.State, got.Error, got.Reply, got.Report)
		}
		// Its agent did nothing, so it says nothing of a new task: one with a planner goes on with it.
		if d := cutDecisionOf(t, got); dos(d) != "look cancel" || !strings.HasPrefix(d.Context, reason.Words(why, false, nil)) || strings.Contains(d.Context, "new task") {
			t.Errorf("%s before its agent started, it waits on %+v", how, d)
		}
		if by := repliesOf(t, s, task.ID); by != "kamar after running to round 1" {
			t.Errorf("%s twice before its agent started, kamar had it go on: %q", how, by)
		}
	}
}

// A task somebody asked to stop, or to move, ends as they asked when kamar worker is stopped too: kamar does not have
// it go on.
func TestATaskSomebodyStoppedIsNotHadGoOnWhenItsWorkerStops(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/code/api", Text: "Stop it", Machine: "laptop"})
	if _, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok {
		t.Fatalf("the laptop claimed nothing: %v", err)
	}
	report := `{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`
	if err := s.Progress(task.ID, json.RawMessage(report)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(task.ID, Stop{By: ByUser}); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(task.ID, Cancelled, json.RawMessage(report), reason.WorkerStopped.Text("name", "laptop")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != Cancelled || got.Reply != "" {
		t.Errorf("the task somebody stopped is %s, told %q", got.State, got.Reply)
	}
	if replies, _ := s.RepliesOf(task.ID); len(replies) != 0 {
		t.Errorf("kamar had the stopped task go on: %+v", replies)
	}
}

// A task the laptop ran and ended done is the laptop's to publish now: if it goes off before it says it opened the pull
// request, it is handed to it again once PublishLease is over, and once it says how it went it is not.
func TestADoneTaskWhoseComputerWentOffBeforeItsPullRequestIsPublishedLater(t *testing.T) {
	s, _ := open(t)
	publish := func(id string) string {
		t.Helper()
		var at string
		if err := s.db.QueryRow(`SELECT publish FROM tasks WHERE id = ?`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	end := func(text string, wantsPR bool, state State, report, why string) Task {
		t.Helper()
		task, _ := s.Add(Task{Source: "/code/api", Text: text, Machine: "laptop", WantsPR: wantsPR})
		if got, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok || got.ID != task.ID {
			t.Fatalf("the laptop claimed %+v, %v, %v", got, ok, err)
		}
		if err := s.Finish(task.ID, state, json.RawMessage(report), why); err != nil {
			t.Fatal(err)
		}
		return task
	}
	done := `{"Worktree":{"Dir":"/w/x"},"Commits":["Add a flag"],"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`
	gone := end("Went off as it published", true, Done, done, "")
	if at := publish(gone.ID); at == "" {
		t.Fatal("the done task is nobody's to publish")
	}
	if got, err := s.TakePublishes("laptop", "dev-laptop"); err != nil || len(got) != 0 {
		t.Fatalf("the laptop was handed %d tasks to publish while it still could, %v", len(got), err)
	}
	// The lease is over.
	if _, err := s.db.Exec(`UPDATE tasks SET publish = ? WHERE id = ?`, stamp(time.Now().Add(-time.Second)), gone.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TakePublishes("laptop", "dev-laptop"); err != nil || len(got) != 1 || got[0].ID != gone.ID {
		t.Fatalf("the laptop back on was handed %+v, %v", got, err)
	}
	if err := s.Published(gone.ID, ""); err != nil || publish(gone.ID) != "" {
		t.Errorf("publishing it did not settle it: %q, %v", publish(gone.ID), err)
	}

	opened := end("Published", true, Done, done, "")
	if err := s.SetPR(opened.ID, 7, "https://github.com/acme/api/pull/7"); err != nil || publish(opened.ID) != "" {
		t.Errorf("the pull request it opened did not settle it: %q, %v", publish(opened.ID), err)
	}
	failed := end("Could not publish", true, Done, done, "")
	if err := s.Finish(failed.ID, Done, json.RawMessage(done), "publishing: the branch adds a credential"); err != nil || publish(failed.ID) != "" {
		t.Errorf("the publishing that failed did not settle it: %q, %v", publish(failed.ID), err)
	}
	for _, task := range []Task{
		end("No pull request", false, Done, done, ""),
		end("Not done, nothing in it", true, NeedsHuman, `{"Worktree":{"Dir":"/w/x"},"NeedsHuman":true}`, "the reviewer and the agent disagree"),
		end("Not done", true, NotDone, done, ""),
	} {
		if at := publish(task.ID); at != "" {
			t.Errorf("%q is the laptop's to publish: %s", task.Text, at)
		}
	}
	if needs := end("Needs a person, with commits", true, NeedsHuman, done, "the reviewer and the agent disagree"); publish(needs.ID) == "" {
		t.Error("the task that needs a person, with commits to show, is nobody's to publish")
	}
}

// quoted is s as a JSON string.
func quoted(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// What a task was told and never heard, which kamar kept as it had the task go on after its computer stopped, goes on
// with it when the user moves it to another computer, whose new agent hears it.
func TestWhatACutTaskNeverHeardGoesWithItToAnotherComputer(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk", "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "laptop"})
	claims(t, s, "laptop", d["laptop"])
	asked := json.RawMessage(`{"Machine":"laptop","Worktree":{"Dir":"/w/one"},"Question":"Which?","Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`)
	must(t, s.Finish(task.ID, Waiting, asked, ""))
	must(t, s.Answer(task.ID, "The second one."))
	claims(t, s, "laptop", d["laptop"])
	// The laptop shuts down before its agent hears the answer.
	must(t, s.Finish(task.ID, Cancelled, asked, reason.WorkerStopped.Text("name", "laptop")))
	if got, _ := s.Get(task.ID); got.State != Queued || !strings.HasPrefix(got.Reply, ComputerBack) || !strings.HasSuffix(got.Reply, toldBefore+"The second one.") {
		t.Fatalf("the cut task is %s, told %q", got.State, got.Reply)
	}
	if _, err := s.ChangeMachine(task.ID, "desk"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); !strings.HasPrefix(got.Reply, MovedOn) || !strings.HasSuffix(got.Reply, toldBefore+"The second one.") {
		t.Errorf("moved to the desk, it is told %q", got.Reply)
	}
}

// What a task was told and never heard, cut once more in the round kamar had it go on, is in the decision it waits on:
// a person who looks at it themselves knows what its agent was to go on with.
func TestWhatACutTaskNeverHeardIsInTheDecisionOfASecondCut(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "laptop")
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Machine: "laptop"})
	claims(t, s, "laptop", d["laptop"])
	asked := json.RawMessage(`{"Machine":"laptop","Worktree":{"Dir":"/w/one"},"Question":"Which?","Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`)
	must(t, s.Finish(task.ID, Waiting, asked, ""))
	must(t, s.Answer(task.ID, "The second one."))
	for range 2 {
		claims(t, s, "laptop", d["laptop"])
		must(t, s.Finish(task.ID, Cancelled, asked, reason.WorkerStopped.Text("name", "laptop")))
	}
	got, _ := s.Get(task.ID)
	if got.State != NeedsHuman {
		t.Fatalf("cut twice before hearing it, the task is %s, told %q", got.State, got.Reply)
	}
	dc := cutDecisionOf(t, got)
	if dos(dc) != "go_on look cancel" || !strings.HasSuffix(dc.Options[0].Say, toldBefore+"The second one.") ||
		!strings.Contains(dc.Context, "It had not heard what it was told last: The second one.") {
		t.Errorf("the decision of the task cut twice: %+v", dc)
	}
	// Told again as the person has it go on there, it is what they asked in the round that hears it.
	must(t, s.Answer(task.ID, UserChose+dc.Options[0].Label+"\n\n"+dc.Options[0].Say))
	claims(t, s, "laptop", d["laptop"])
	got, _ = s.Get(task.ID)
	must(t, s.Finish(task.ID, Done, json.RawMessage(`{"Rounds":[{"Number":1,"Asked":"Which?"},{"Number":2,"Told":`+quoted(got.Reply)+`}]}`), ""))
	if m, err := s.Measures([]string{task.ID}); err != nil || len(m[task.ID].Rounds) != 2 || m[task.ID].Rounds[1].Said != "The second one." {
		t.Errorf("of a round told %q it keeps %+v, %v", got.Reply, m[task.ID], err)
	}
}

// Why a task was cut starts the context of its question in Spanish as a sentence does, with the names it may start with
// as they are, and in English as kamar says it.
func TestWhyATaskWasCutStartsASentence(t *testing.T) {
	stopped, gone := reason.WorkerStopped.Text("name", "laptop"), reason.ComputerGoneSince.Text("name", "laptop", "at", "2026-12-27T03:00:00Z")
	for _, tc := range []struct {
		why     string
		es      bool
		context string
	}{
		{stopped, true, "Se paró kamar en laptop"},
		{stopped, false, "kamar was stopped on laptop"},
		{gone, true, "laptop no responde desde 2026-12-27 03:00"},
		{gone, false, "the computer running it"},
		{"", true, "."},
	} {
		if got := cutStop(tc.why, "laptop", cutReport{}, "", Writing{Spanish: tc.es}).Context; !strings.HasPrefix(got, tc.context) {
			t.Errorf("in Spanish %v, the context of %q is %q", tc.es, tc.why, got)
		}
	}
}
