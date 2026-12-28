package queue

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func openIssue(t *testing.T, s *store.Store, title string, start store.Start, after ...string) store.OwnIssue {
	t.Helper()
	i, err := s.AddOwnIssue(store.OwnIssue{Title: title, Project: "Bloom", Source: "/src", Start: start, After: after}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func issueOf(t *testing.T, s *store.Store, ref string) store.OwnIssue {
	t.Helper()
	i, err := s.GetOwnIssue(ref)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// queued are the titles of the tasks in the queue, the first that went in first.
func queued(t *testing.T, s *store.Store) string {
	t.Helper()
	tasks, err := s.Queued()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range tasks {
		out = append(out, firstLine(x.Text))
	}
	return strings.Join(out, ", ")
}

// outcome has the task of an issue end as state.
func outcome(t *testing.T, s *store.Store, ref string, state store.State) store.Task {
	t.Helper()
	id := issueOf(t, s, ref).Task
	if err := s.Start(id); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(id, state, nil, ""); err != nil {
		t.Fatal(err)
	}
	return stateOf(t, s, id)
}

func TestTasksAndIssuesStartInTheirOneOrderAsSlotsAllow(t *testing.T) {
	set := &config.Autostart{On: true}
	s, a := autostart(t, set)
	a.Agents = 2
	backlogTask(t, s, "task one", store.Auto)
	first := openIssue(t, s, "issue one", store.Auto)
	backlogTask(t, s, "task two", store.Auto)
	openIssue(t, s, "issue two", store.Auto)
	if err := s.Move(first.Ref, 0); err != nil {
		t.Fatal(err)
	}
	look := pass(t, a, time.Now())
	if got := queued(t, s); got != "issue one, task one" && got != "task one, issue one" {
		t.Errorf("with two slots the queue has %q", got)
	}
	if len(look.Issues) != 2 || !look.Issues[0].Now || look.Issues[0].Position != 0 || look.Issues[1].Waits != WaitsSlot || look.Issues[1].Position != 3 || look.Tasks[1].Waits != WaitsSlot {
		t.Errorf("the issues stand %+v, and the tasks %+v", look.Issues, look.Tasks)
	}
	if i := issueOf(t, s, first.Ref); i.State != store.IssueRunning || stateOf(t, s, i.Task).OwnIssue != first.Ref {
		t.Errorf("the first issue is %+v", i)
	}
}

func TestATaskPutFirstStartsAheadOfTheIssuesThatWere(t *testing.T) {
	set := &config.Autostart{On: true}
	s, a := autostart(t, set)
	issue := openIssue(t, s, "issue one", store.Auto)
	task := backlogTask(t, s, "task one", store.Auto)
	if err := s.Move(issue.Ref, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(task.ID, 0); err != nil {
		t.Fatal(err)
	}
	look := pass(t, a, time.Now())
	if got := queued(t, s); got != "task one" {
		t.Errorf("with one slot the queue has %q", got)
	}
	if len(look.Issues) != 1 || look.Issues[0].Position != 1 || look.Issues[0].Waits != WaitsSlot {
		t.Errorf("the issue behind it stands %+v", look.Issues)
	}
}

func TestIssuesStartOnlyWhenTheSwitchesSay(t *testing.T) {
	set := &config.Autostart{}
	s, a := autostart(t, set)
	a.Agents = 5
	auto, manual := openIssue(t, s, "auto", store.Auto), openIssue(t, s, "manual", store.Manual)
	if look := pass(t, a, time.Now()); look.Issues[0].Waits != WaitsOff || look.Issues[1].Waits != WaitsManual || queued(t, s) != "" {
		t.Errorf("with the switch off the issues stand %+v, and the queue has %q", look.Issues, queued(t, s))
	}
	if a.IssueStartsAlone(auto) {
		t.Error("with the switch off an automatic issue starts alone")
	}
	set.On = true
	if !a.IssueStartsAlone(auto) || a.IssueStartsAlone(manual) {
		t.Error("with the switch on only the automatic issue starts alone")
	}
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if look := pass(t, a, time.Now()); look.Issues[0].Waits != WaitsPaused {
		t.Errorf("with the queue paused the issue stands %+v", look.Issues[0])
	}
	if err := s.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	pass(t, a, time.Now())
	if got := queued(t, s); got != "auto" {
		t.Errorf("with the switch on the queue has %q", got)
	}
	set.Manual = true
	pass(t, a, time.Now())
	if got := queued(t, s); !strings.Contains(got, "manual") {
		t.Errorf("with manual ones pulled too the queue has %q", got)
	}
}

func TestAnIssueNeverStartsTwice(t *testing.T) {
	set := &config.Autostart{On: true, Manual: true}
	s, a := autostart(t, set)
	a.Agents = 5
	i := openIssue(t, s, "once", store.Auto)
	for range 3 {
		pass(t, a, time.Now())
	}
	outcome(t, s, i.Ref, store.Failed)
	pass(t, a, time.Now())
	if all, _ := s.List(10); len(all) != 1 {
		t.Errorf("while its task goes on, or can, the issue has %d tasks", len(all))
	}
	// Cancelled, it is open again, and it waits for the user, or else it would start each time they stop it.
	task := issueOf(t, s, i.Ref).Task
	if err := s.Answer(task, "go on"); err != nil {
		t.Fatal(err)
	}
	outcome(t, s, i.Ref, store.Cancelled)
	if look := pass(t, a, time.Now()); len(look.Issues) != 1 || look.Issues[0].Waits != WaitsManual {
		t.Errorf("once its task is cancelled the issue stands %+v", look.Issues)
	}
	again := issueOf(t, s, i.Ref)
	again.Start = store.Auto
	if err := s.EditOwnIssue(again); err != nil {
		t.Fatal(err)
	}
	pass(t, a, time.Now())
	if got := issueOf(t, s, i.Ref); got.State != store.IssueRunning || got.Task == task {
		t.Errorf("once the user says so again the issue is %s, of %s", got.State, got.Task)
	}
}

func TestWhatGoesAfterAnIssueWaitsForItWhateverItsTask(t *testing.T) {
	set := &config.Autostart{On: true}
	s, a := autostart(t, set)
	a.Agents = 5
	before := openIssue(t, s, "before", store.Auto)
	next, task := openIssue(t, s, "next", store.Auto, "blo-1"), backlogTask(t, s, "task", store.Auto, before.Ref)
	last := openIssue(t, s, "last", store.Auto, task.ID)
	if !a.IssueStartsAlone(next) || !a.StartsAlone(task) || !a.IssueStartsAlone(last) {
		t.Error("what goes after an issue that starts on its own does not")
	}
	look := pass(t, a, time.Now())
	if got := queued(t, s); got != "before" || look.Issues[1].Waits != WaitsAfter || look.Tasks[0].Waits != WaitsAfter {
		t.Errorf("the queue has %q, and what goes after stands %+v and %+v", got, look.Issues[1], look.Tasks[0])
	}
	outcome(t, s, before.Ref, store.Cancelled)
	if look = pass(t, a, time.Now()); issueOf(t, s, next.Ref).Demoted != nil || stateOf(t, s, task.ID).Demoted != nil || queued(t, s) != "" {
		t.Errorf("with the first task cancelled, what goes after stands %+v, %+v", look.Issues, look.Tasks)
	}
	if _, err := s.StartOwnIssue(issueOf(t, s, before.Ref), store.Task{Source: "/src", Text: "before again", WantsPR: true}); err != nil {
		t.Fatal(err)
	}
	done := outcome(t, s, before.Ref, store.Done)
	if err := s.SetPR(done.ID, 4, "https://github.com/acme/api/pull/4"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.SavePull(store.Pull{Repo: "acme/api", TaskID: done.ID, Pull: github.Pull{Number: 4, State: "open"}}); err != nil {
		t.Fatal(err)
	}
	if pass(t, a, now); queued(t, s) != "" {
		t.Errorf("before the pull request merges the queue has %q", queued(t, s))
	}
	if err := s.SavePull(store.Pull{Repo: "acme/api", TaskID: done.ID, Pull: github.Pull{Number: 4, State: "closed", Merged: &now}}); err != nil {
		t.Fatal(err)
	}
	pass(t, a, now)
	if got := queued(t, s); !strings.Contains(got, "next") || !strings.Contains(got, "task") || strings.Contains(got, "last") {
		t.Errorf("once the issue is done the queue has %q", got)
	}
}

func TestWhatGoesAfterADroppedIssueGoesBackToManual(t *testing.T) {
	set := &config.Autostart{On: true}
	s, a := autostart(t, set)
	before := openIssue(t, s, "before", store.Manual)
	next, task := openIssue(t, s, "next", store.Auto, before.Ref), backlogTask(t, s, "task", store.Auto, before.Ref)
	if a.IssueStartsAlone(next) || a.StartsAlone(task) {
		t.Error("what goes after an issue only the user starts starts alone")
	}
	if err := s.DropOwnIssue(before.Ref); err != nil {
		t.Fatal(err)
	}
	pass(t, a, time.Now())
	if i := issueOf(t, s, next.Ref); i.Start != store.Manual || i.Demoted == nil || i.Demoted.After != before.Ref {
		t.Errorf("the issue after it is %+v", i)
	}
	if got := stateOf(t, s, task.ID); got.Start != store.Manual || got.Demoted == nil || got.Demoted.After != before.Ref {
		t.Errorf("the task after it is %+v", got)
	}
}

func TestAnIssueWithNoRepositoryWaitsForOne(t *testing.T) {
	s, a := autostart(t, &config.Autostart{On: true})
	i, err := s.AddOwnIssue(store.OwnIssue{Title: "x", Project: "Bloom", Start: store.Auto}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if look := pass(t, a, time.Now()); look.Issues[0].Waits != WaitsNoRepo || a.IssueStartsAlone(i) || queued(t, s) != "" {
		t.Errorf("it stands %+v", look.Issues[0])
	}
}

func TestAnIssueThatCannotStartLeavesItsSlotToTheNext(t *testing.T) {
	for what, cannot := range map[string]func(a *Autostart){
		"its repository is no longer kamar's": func(a *Autostart) { a.HasRepo = func(source string) bool { return source != "/gone" } },
		"its task could not be made": func(a *Autostart) {
			a.IssueTask = func(i store.OwnIssue) (store.Task, error) {
				if i.Source == "/gone" {
					return store.Task{}, errors.New("no such repository")
				}
				return store.Task{Source: i.Source, Text: i.Title}, nil
			}
		},
	} {
		s, a := autostart(t, &config.Autostart{On: true})
		a.Agents = 1
		cannot(a)
		gone, err := s.AddOwnIssue(store.OwnIssue{Title: "gone", Project: "Bloom", Source: "/gone", Start: store.Auto}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		next := openIssue(t, s, "next", store.Auto)
		look := pass(t, a, time.Now())
		if got := queued(t, s); got != "next" || issueOf(t, s, next.Ref).State != store.IssueRunning {
			t.Errorf("%s: the queue has %q, want the one behind", what, got)
		}
		if look.Issues[0].Now || issueOf(t, s, gone.Ref).State != store.IssueOpen {
			t.Errorf("%s: it stands %+v", what, look.Issues[0])
		}
		if a.HasRepo != nil && (look.Issues[0].Waits != WaitsNoRepo || a.IssueStartsAlone(gone)) {
			t.Errorf("%s: it stands %+v, want it to wait for a repository", what, look.Issues[0])
		}
	}
}
