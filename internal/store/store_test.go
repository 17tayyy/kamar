package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/reason"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "kamar.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func TestTasksGoThroughTheQueueInOrder(t *testing.T) {
	s, _ := open(t)
	first, err := s.Add(Task{Source: "/code/api", Text: "Fix the pager", Gates: []gates.Gate{{Name: "test", Command: "go test ./..."}}, WantsPR: true})
	if err != nil {
		t.Fatal(err)
	}
	second, _ := s.Add(Task{Source: "/code/web", Text: "Fix the header"})
	if len(first.ID) != 8 || first.State != Queued || first.ID == second.ID {
		t.Fatalf("Add = %+v", first)
	}
	got, ok, err := s.Claim()
	if err != nil || !ok || got.ID != first.ID || got.State != Running || got.Started.IsZero() || !got.WantsPR || got.Gates[0].Command != "go test ./..." {
		t.Fatalf("Claim = %+v, %v, %v", got, ok, err)
	}
	if again, _ := s.Get(first.ID); again.State != Running {
		t.Errorf("a claimed task is %s", again.State)
	}
	if got, _, _ := s.Claim(); got.ID != second.ID {
		t.Errorf("the second claim took %s", got.ID)
	}
	if _, ok, err := s.Claim(); ok || err != nil {
		t.Errorf("an empty queue gave a task: %v %v", ok, err)
	}

	report := json.RawMessage(`{"ID":"x","Commits":["fix"]}`)
	if err := s.Finish(first.ID, Done, report, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPR(first.ID, 7, "https://github.com/acme/api/pull/7"); err != nil {
		t.Fatal(err)
	}
	done, err := s.Get(first.ID[:5])
	if err != nil || done.State != Done || string(done.Report) != string(report) || done.PRNumber != 7 || done.Finished.IsZero() {
		t.Errorf("Get by a prefix = %+v, %v", done, err)
	}
	if list, _ := s.List(10); len(list) != 2 || list[0].ID != second.ID {
		t.Errorf("List = %+v", list)
	}
}

func TestCancellingTakesAQueuedTaskOutAndAsksARunningOneToStop(t *testing.T) {
	s, _ := open(t)
	queued, _ := s.Add(Task{Source: "a", Text: "x"})
	if stopping, err := s.Cancel(queued.ID, Stop{By: StopByUser}); stopping || err != nil {
		t.Fatalf("Cancel = %v, %v", stopping, err)
	}
	if got, _ := s.Get(queued.ID); got.State != Cancelled {
		t.Errorf("state = %s", got.State)
	}
	if _, ok, _ := s.Claim(); ok {
		t.Error("a cancelled task was claimed")
	}
	running, _ := s.Add(Task{Source: "a", Text: "y"})
	if err := s.Start(running.ID); err != nil {
		t.Fatal(err)
	}
	if asked, _ := s.StopAsked(running.ID); asked {
		t.Error("a stop was asked before anyone asked it")
	}
	if stopping, err := s.Cancel(running.ID, Stop{By: StopByUser}); !stopping || err != nil {
		t.Fatalf("Cancel of a running task = %v, %v", stopping, err)
	}
	if asked, _ := s.StopAsked(running.ID); !asked {
		t.Error("the stop was not asked")
	}
	if got, _ := s.Get(running.ID); got.State != Running || got.StopAsked.IsZero() {
		t.Errorf("a running task asked to stop = %+v", got)
	}
	if err := s.Finish(running.ID, Cancelled, nil, "stopped"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(running.ID, Stop{By: StopByUser}); err == nil || !strings.Contains(err.Error(), "is cancelled") {
		t.Errorf("cancelling an ended task: %v", err)
	}
	if _, err := s.Cancel("nope", Stop{By: StopByUser}); !errors.Is(err, ErrNotFound) {
		t.Errorf("cancelling a missing task: %v", err)
	}
}

// A task that waits for a person or for the user's answer is cancelled at once, as when the user picks to cancel it in
// its decision: it keeps who, when and why, and its worktree stays where it is.
func TestCancellingATaskThatWaitsForAPerson(t *testing.T) {
	s, _ := open(t)
	for _, state := range []State{NeedsHuman, Waiting} {
		task, _ := s.Add(Task{Source: "a", Text: "x", Machine: "desk"})
		if err := s.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(task.ID, state, json.RawMessage(`{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"}}`), ""); err != nil {
			t.Fatal(err)
		}
		if stopping, err := s.Cancel(task.ID, Stop{By: StopByUser, Name: "phone", Reason: "not worth it"}); stopping || err != nil {
			t.Fatalf("Cancel of a task %s = %v, %v", state, stopping, err)
		}
		got, _ := s.Get(task.ID)
		if got.State != Cancelled || got.Finished.IsZero() || got.Machine != "desk" || !strings.Contains(string(got.Report), "/w/x") {
			t.Errorf("a task %s cancelled = %+v", state, got)
		}
		if got.Stopped == nil || got.Stopped.By != StopByUser || got.Stopped.Name != "phone" || got.Stopped.Reason != "not worth it" || got.Stopped.At.IsZero() {
			t.Errorf("a task %s cancelled keeps %+v", state, got.Stopped)
		}
	}
	for _, state := range []State{Done, NotDone, Failed} {
		task, _ := s.Add(Task{Source: "a", Text: "y"})
		s.Start(task.ID)
		if err := s.Finish(task.ID, state, nil, ""); err != nil {
			t.Fatal(err)
		}
		_, err := s.Cancel(task.ID, Stop{By: StopByUser})
		if err == nil || !strings.Contains(err.Error(), "it has ended") {
			t.Errorf("cancelling a task %s: %v", state, err)
		}
		if got, _ := s.Get(task.ID); got.State != state || got.Stopped != nil && got.Stopped.By == StopByUser {
			t.Errorf("a task %s that could not be cancelled = %+v", state, got)
		}
	}
}

func TestOnlyTasksOfAGoneProcessAreAbandoned(t *testing.T) {
	s, _ := open(t)
	a, _ := s.Add(Task{Source: "a", Text: "x"})
	s.Add(Task{Source: "a", Text: "y"})
	s.Claim()
	if n, err := s.Abandon("kamar stopped", func(int) bool { return true }); n != 0 || err != nil {
		t.Errorf("a task of a live process was abandoned: %d, %v", n, err)
	}
	var asked int
	if n, err := s.Abandon("kamar stopped", func(pid int) bool { asked = pid; return false }); n != 1 || err != nil {
		t.Errorf("Abandon = %d, %v", n, err)
	}
	if asked != os.Getpid() {
		t.Errorf("the task was claimed by %d, not this process", asked)
	}
	if got, _ := s.Get(a.ID); got.State != Failed || got.Error != "kamar stopped" {
		t.Errorf("an abandoned task: %+v", got)
	}
}

func TestATaskKnowsItsIssue(t *testing.T) {
	s, _ := open(t)
	if _, ok, err := s.ForIssue("ENG-1"); ok || err != nil {
		t.Errorf("an issue without tasks: %v %v", ok, err)
	}
	first, _ := s.Add(Task{Issue: "ENG-1", Source: "a", Text: "x"})
	s.Add(Task{Source: "a", Text: "y"})
	got, ok, err := s.ForIssue("ENG-1")
	if err != nil || !ok || got.ID != first.ID || got.Issue != "ENG-1" {
		t.Errorf("ForIssue = %+v, %v, %v", got, ok, err)
	}
}

func TestADatabaseOfTheFirstVersionIsMigrated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateTo(db, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tasks (id, source, text, state, created_at) VALUES ('old1', 'a', 'x', 'done', '2026-11-13T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.Get("old1"); err != nil || got.Issue != "" || got.State != Done {
		t.Errorf("an old task after the migration: %+v, %v", got, err)
	}
}

func TestGetSaysWhatIsWrong(t *testing.T) {
	s, _ := open(t)
	s.Add(Task{Source: "a", Text: "x"})
	if _, err := s.Get("zz"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown id: %v", err)
	}
	if _, err := s.Get(""); !errors.Is(err, ErrNotFound) {
		t.Errorf("an empty id: %v", err)
	}
	if _, err := s.Get("%"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a wildcard: %v", err)
	}
}

func TestUsageIsTheLatestKnown(t *testing.T) {
	s, _ := open(t)
	if u, at, err := s.Usage(); err != nil || !at.IsZero() || u.Status != "" {
		t.Errorf("before any run: %+v %v %v", u, at, err)
	}
	reset := time.Unix(1794618000, 0)
	if err := s.SetUsage(agent.Usage{Status: "allowed", SevenDay: agent.Window{Utilization: 0.58, ResetsAt: reset}}); err != nil {
		t.Fatal(err)
	}
	u, at, err := s.Usage()
	if err != nil || u.SevenDay.Utilization != 0.58 || !u.SevenDay.ResetsAt.Equal(reset) || at.IsZero() {
		t.Errorf("Usage = %+v %v %v", u, at, err)
	}
}

func TestTasksOnTheUsersComputers(t *testing.T) {
	s, _ := open(t)
	cloud, _ := s.Add(Task{Source: "/code/api", Text: "on the server"})
	desk, _ := s.Add(Task{Source: "/code/api", Text: "on the desktop", Machine: "desktop"})
	if got, ok, err := s.Claim(); err != nil || !ok || got.ID != cloud.ID {
		t.Fatalf("the server claimed %+v, %v, %v", got, ok, err)
	}
	if _, ok, _ := s.Claim(); ok {
		t.Fatal("the server claimed a task of the desktop")
	}
	if _, ok, _ := s.ClaimFor("laptop", "dev-laptop"); ok {
		t.Fatal("the laptop claimed a task of the desktop")
	}
	got, ok, err := s.ClaimFor("desktop", "dev-desk")
	if err != nil || !ok || got.ID != desk.ID || got.Worker != "dev-desk" || got.Lease.IsZero() || got.State != Running {
		t.Fatalf("the desktop claimed %+v, %v, %v", got, ok, err)
	}
	if running, err := s.Running(); err != nil || len(running) != 2 || running[0].ID != cloud.ID || running[1].Machine != "desktop" {
		t.Errorf("Running = %+v, %v", running, err)
	}
	if !s.Mine(desk.ID, "dev-desk") || s.Mine(desk.ID, "dev-laptop") {
		t.Error("Mine does not tell who runs the task")
	}
	if stop, err := s.Renew("dev-desk", []string{desk.ID, "gone"}); err != nil || len(stop) != 1 || stop[0] != "gone" {
		t.Errorf("Renew = %v, %v", stop, err)
	}
	s.Cancel(desk.ID, Stop{By: StopByUser})
	if stop, _ := s.Renew("dev-desk", []string{desk.ID}); len(stop) != 1 {
		t.Errorf("a task someone asked to stop was not given up: %v", stop)
	}
	if n, err := s.Abandon("kamar stopped", func(int) bool { return false }); err != nil || n != 1 {
		t.Errorf("Abandon = %d, %v: it should only take the server's own task", n, err)
	}
	if n, err := s.Lapse(time.Hour); err != nil || n != 0 {
		t.Errorf("Lapse took a task renewed a moment ago: %d, %v", n, err)
	}
	if n, err := s.Lapse(-time.Second); err != nil || n != 1 {
		t.Errorf("Lapse = %d, %v", n, err)
	}
	// The user had asked to stop it: it ends cancelled, by them, as it would have once the desktop said so.
	if after, _ := s.Get(desk.ID); after.State != Cancelled || !strings.HasPrefix(after.Error, "the computer running it, desktop, stopped answering at 20") ||
		after.Stopped == nil || after.Stopped.By != StopByUser {
		t.Errorf("after the desktop went quiet: %+v", after)
	}

	p, _ := s.StartPairing("desk")
	d, _ := s.ApprovePairing(p.Code)
	p2, _ := s.StartPairing("desk again")
	d2, _ := s.ApprovePairing(p2.Code)
	if err := s.SetMachine(d.ID, "desktop", 4); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMachine(d2.ID, "desktop", 2); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.Machines(); len(ms) != 1 || ms[0].Device != d2.ID || ms[0].Slots != 2 || !ms[0].Online(time.Now()) || ms[0].Version != "" {
		t.Errorf("machines = %+v", ms)
	}
	if err := s.SetMachineVersion(d2.ID, "abc1234"); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.Machines(); len(ms) != 1 || ms[0].Version != "abc1234" {
		t.Errorf("machines after saying its version = %+v", ms)
	}
}

func TestWhatTheUserAddsGoesInTheAnswerATaskHasNotStartedOn(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "a", Text: "x"})
	add := func(when string, want bool) {
		t.Helper()
		if got, err := s.AddToAnswer(task.ID, "and C"); err != nil || got != want {
			t.Errorf("adding to it %s = %v, %v", when, got, err)
		}
	}
	add("before it ever ran", false)
	s.Start(task.ID)
	add("while it runs", false)
	s.Finish(task.ID, Done, []byte(`{}`), "")
	add("once done", false)
	if err := s.GoOnForKamar(task.ID, "its CI failed"); err != nil {
		t.Fatal(err)
	}
	add("when kamar had it go on", false)
	s.Start(task.ID)
	s.Finish(task.ID, Done, []byte(`{}`), "")
	if err := s.Answer(task.ID, "B"); err != nil {
		t.Fatal(err)
	}
	add("when the user had it go on", true)
	if got, _ := s.Get(task.ID); got.State != Queued || !strings.HasPrefix(got.Reply, "B\n") || !strings.HasSuffix(got.Reply, "and C") {
		t.Errorf("the task = %s, told %q", got.State, got.Reply)
	}

	s.Start(task.ID)
	s.Finish(task.ID, Done, []byte(`{}`), "")
	if err := s.GoOnForKamar(task.ID, reason.DecisionsAgainst.Text()+"decisions it made"); err != nil {
		t.Fatal(err)
	}
	add("when kamar wants its decisions changed", true)
	if all, _ := s.RepliesOf(task.ID); len(all) != 3 || all[0].By != ByKamar || all[2].By != ByUser {
		t.Errorf("once the user added to what kamar told it, its replies are %+v", all)
	}
}

func TestWhatTheUserAddsToARoundKamarDecidedAloneMakesItTheirs(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "a", Text: "x"})
	s.Start(task.ID)
	s.Finish(task.ID, Done, []byte(`{}`), "")
	if err := s.GoOnForKamar(task.ID, DecidedAlone+"\n\nChange it to: lowercase"); err != nil {
		t.Fatal(err)
	}
	if gone, err := s.WentOnByUser(); err != nil || gone[task.ID] != 0 {
		t.Fatalf("the user had it go on %d times, %v; want none", gone[task.ID], err)
	}
	if added, err := s.AddToAnswer(task.ID, "and C"); err != nil || !added {
		t.Fatalf("adding to it = %v, %v", added, err)
	}
	if got, _ := s.Get(task.ID); !strings.HasPrefix(got.Reply, DecidedAlone) || !strings.HasSuffix(got.Reply, "The user also says:\nand C") {
		t.Errorf("it was told %q", got.Reply)
	}
	if gone, _ := s.WentOnByUser(); gone[task.ID] != 1 {
		t.Errorf("with what the user added, they had it go on %d times, want 1", gone[task.ID])
	}
}

func TestAnAnswerQueuesATaskAgainWhereItRan(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "a", Text: "x", Machine: "workstation"})
	if _, ok, _ := s.ClaimFor("workstation", "d1"); !ok {
		t.Fatal("the task was not claimed")
	}
	if err := s.Answer(task.ID, "B"); err == nil || !strings.Contains(err.Error(), "is running") {
		t.Errorf("answering a running task: %v", err)
	}
	if err := s.Finish(task.ID, Waiting, []byte(`{"Question":"A or B?"}`), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(task.ID, "B"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != Queued || got.Reply != "B" || got.Machine != "workstation" || !got.Finished.IsZero() || len(got.Report) == 0 {
		t.Fatalf("an answered task = %+v", got)
	}
	if _, ok, _ := s.Claim(); ok {
		t.Error("kamar's server took a task that runs on a computer")
	}
	claimed, ok, _ := s.ClaimFor("workstation", "d1")
	if !ok || claimed.Reply != "B" {
		t.Fatalf("the computer got %+v, %v", claimed, ok)
	}
	if err := s.Finish(task.ID, Done, []byte(`{}`), ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.Reply != "" {
		t.Errorf("the answer stayed once the task ran again: %q", got.Reply)
	}
	if err := s.Answer(task.ID, "more"); err != nil {
		t.Errorf("a done task does not go on with the user's review: %v", err)
	}
	if err := s.Answer("nope", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("answering no task: %v", err)
	}
}

func TestEndedShortWithReadsTheRoundsOfAReportHoweverItIsSpaced(t *testing.T) {
	s, _ := open(t)
	add := func(state State, pr int, report string) string {
		task, err := s.Add(Task{Source: "/src", Text: "x"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE tasks SET state = ?, pr_number = ?, report = ? WHERE id = ?`, state, pr, report, task.ID); err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	compact := add(NeedsHuman, 7, `{"Rounds":[{"Number":1},{"Number":2,"Told":"Kamar: catch up #7"},{"Number":3}]}`)
	spaced := add(Failed, 8, `{"Rounds": [{"Number": 1, "Told": "Kamar: catch up #8"}]}`)
	add(Done, 9, `{"Rounds":[{"Told":"Kamar: catch up #9"}]}`)
	add(NeedsHuman, 0, `{"Rounds":[{"Told":"Kamar: catch up"}]}`)
	add(NeedsHuman, 10, `{"Rounds":[{"Told":"Please, Kamar: catch up #10"}]}`)
	add(NeedsHuman, 11, `not json`)
	ts, err := s.EndedShortWith("Kamar: catch up")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, task := range ts {
		ids = append(ids, task.ID)
	}
	if want := []string{compact, spaced}; !slices.Equal(ids, want) {
		t.Errorf("EndedShortWith = %v, not %v", ids, want)
	}
}

func TestATaskCutOnAQuietComputerGoesOnOnceARound(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/code/api", Text: "Cut", Machine: "desk"})
	cut := func(report string, still ...string) Task {
		t.Helper()
		got, ok, err := s.ClaimFor("desk", "dev-desk", still...)
		if err != nil || !ok || got.ID != task.ID {
			t.Fatalf("the desk claimed %+v, %v, %v", got, ok, err)
		}
		if err := s.Progress(task.ID, json.RawMessage(report)); err != nil {
			t.Fatal(err)
		}
		before, _ := s.Version()
		if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
		if v, _ := s.Version(); v == before {
			t.Error("the store's version stayed as it was, so the apps and kamar watch do not hear of it")
		}
		after, _ := s.Get(task.ID)
		return after
	}
	first := `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`
	if got := cut(first); got.State != Queued || got.Reply != ComputerBack || got.Machine != "desk" {
		t.Fatalf("cut once: %s %q on %q", got.State, got.Reply, got.Machine)
	}
	if _, ok, _ := s.ClaimFor("desk", "dev-desk", task.ID); ok {
		t.Fatal("the desk got the task again while it still ran its cut run")
	}
	// The round kamar started went on, and the reviewer sent the task to a new round, which is cut: that one goes on too.
	later := `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true},{"Number":2,"Agent":{"SessionID":"s1"},"Told":"` + ComputerBack + `"},` +
		`{"Number":3,"Agent":{"SessionID":"s1"},"Cut":true}]}`
	if got := cut(later); got.State != Queued || got.Reply != ComputerBack {
		t.Fatalf("cut in a new round: %s %q", got.State, got.Reply)
	}
	// The run that went on is cut again before it said how it goes: its round is still the one kamar had go on.
	again, ok, err := s.ClaimFor("desk", "dev-desk")
	if err != nil || !ok || again.ID != task.ID {
		t.Fatalf("the desk claimed %+v, %v, %v", again, ok, err)
	}
	if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
		t.Fatalf("Lapse = %d, %v", n, err)
	}
	if got, _ := s.Get(task.ID); got.State != NeedsHuman || !strings.HasPrefix(got.Error, "the computer running it, desk, stopped answering at 20") ||
		strings.Contains(string(got.Report), "KamarWentOn") || !strings.Contains(string(got.Report), `"do":"go_on"`) {
		t.Fatalf("cut again before the run that went on said how it goes: %s %q %s", got.State, got.Error, got.Report)
	}
	if err := s.Answer(task.ID, "Go on"); err != nil {
		t.Fatal(err)
	}
	told := `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true},{"Number":2,"Agent":{"SessionID":"s1"},"Told":"` + ComputerBack + `"},` +
		`{"Number":3,"Agent":{"SessionID":"s1"},"Cut":true},{"Number":4,"Agent":{"SessionID":"s1"},"Told":"Go on","Cut":true}]}`
	if got := cut(told); got.State != Queued || got.Reply != ComputerBack {
		t.Fatalf("cut after a person had it go on: %s %q", got.State, got.Reply)
	}
	same := `{"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true},{"Number":2,"Agent":{"SessionID":"s1"},"Told":"` + ComputerBack + `"},` +
		`{"Number":3,"Agent":{"SessionID":"s1"},"Cut":true},{"Number":4,"Agent":{"SessionID":"s1"},"Told":"Go on","Cut":true},` +
		`{"Number":5,"Agent":{"SessionID":"s1"},"Told":"` + ComputerBack + `","Cut":true}]}`
	if got := cut(same); got.State != NeedsHuman || !strings.HasPrefix(got.Error, "the computer running it, desk, stopped answering at 20") {
		t.Fatalf("cut again in the round that went on: %s %q", got.State, got.Error)
	}
	if replies, _ := s.RepliesOf(task.ID); len(replies) != 4 || replies[0].By != ByKamar || replies[1].By != ByKamar ||
		replies[2].By != ByUser || replies[3].By != ByKamar {
		t.Errorf("kamar's going on was kept as %+v", replies)
	}
}
