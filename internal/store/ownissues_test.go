package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

func ownIssue(t *testing.T, s *Store, i OwnIssue) OwnIssue {
	t.Helper()
	if i.Project == "" {
		i.Project = "Bloom"
	}
	if i.Source == "" {
		i.Source = "https://github.com/acme/api.git"
	}
	got, err := s.AddOwnIssue(i, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func issueState(t *testing.T, s *Store, ref string) IssueState {
	t.Helper()
	i, err := s.GetOwnIssue(ref)
	if err != nil {
		t.Fatal(err)
	}
	return i.State
}

// before is the step this change adds: the ones of a database of before it come first.
const before = "202612231722-create-ideas-and-own-issues"

func TestADatabaseOfBeforeTheIdeasKeepsItsTasksAndTakesThem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == before })
	must(t, migrateTo(db, at))
	report := `{"Why":"it needs you","NeedsHuman":true,"Rounds":[]}`
	for i, id := range []string{"aaaa1111", "bbbb2222"} {
		_, err := db.Exec(`INSERT INTO tasks (id, issue, source, text, state, created_at, position, own_gates, after_tasks, handed, report)
			VALUES (?, 'ENG-7', '/src', 'keep me', 'backlog', ?, ?, 1, '["cccc3333"]', '', ?)`, id, stamp(time.Now()), i+1, report)
		must(t, err)
	}
	must(t, db.Close())

	s, err := Open(path)
	must(t, err)
	defer s.Close()
	got, err := s.Get("aaaa1111")
	if err != nil || got.Text != "keep me" || got.Issue != "ENG-7" || !got.OwnGates || string(got.Report) != report || !slices.Equal(got.After, []string{"cccc3333"}) {
		t.Errorf("the task of before: %+v, %v", got, err)
	}
	if got.OwnIssue != "" || got.Files != nil || got.IssueRef() != "ENG-7" {
		t.Errorf("the task of before has the issue %q and the files %v", got.OwnIssue, got.Files)
	}
	if line, err := s.Glance("bbbb2222"); err != nil || !strings.Contains(string(line.Outline), "it needs you") {
		t.Errorf("the outline of before: %s, %v", line.Outline, err)
	}
	fresh, _ := open(t)
	if strings.Join(schema(t, s.db), "\n") != strings.Join(schema(t, fresh.db), "\n") {
		t.Errorf("the schema of the database of before differs from a new one's")
	}
	i, err := s.AddIdea(Idea{Text: "Gift cards", Files: []Capture{{ID: "f1-a.png", Name: "a.png"}}})
	must(t, err)
	made := ownIssue(t, s, OwnIssue{Title: "Gift cards", Idea: i.ID})
	if made.Ref != "BLO-1" || made.Position != 3 {
		t.Errorf("the first issue is %s at %d, want BLO-1 behind the two tasks", made.Ref, made.Position)
	}
}

func TestAnIdeaIsNotedEditedOrderedDroppedTakenBackAndMadeAnIssue(t *testing.T) {
	s, _ := open(t)
	if _, err := s.AddIdea(Idea{Text: " "}); err == nil {
		t.Error("an idea with nothing in it was kept")
	}
	first, err := s.AddIdea(Idea{Text: "first", Origin: FromSession, Session: "s1"})
	must(t, err)
	second, err := s.AddIdea(Idea{Text: "second", Files: []Capture{{ID: "f1-a.png", Name: "a.png", Type: "image/png", Size: 3}}})
	must(t, err)
	texts := func() string {
		t.Helper()
		all, err := s.OpenIdeas()
		must(t, err)
		var out []string
		for _, i := range all {
			out = append(out, i.Text)
		}
		return strings.Join(out, ", ")
	}
	if got := texts(); got != "second, first" {
		t.Errorf("the ideas are %s, want the newest first", got)
	}
	must(t, s.MoveIdea(first.ID, 0))
	must(t, s.EditIdea(first.ID, "first, better", nil, "Bloom"))
	if got := texts(); got != "first, better, second" {
		t.Errorf("once moved and edited, the ideas are %s", got)
	}
	if i, err := s.GetIdea(first.ID); err != nil || i.Origin != FromSession || i.Session != "s1" || i.Project != "Bloom" || i.Created.IsZero() {
		t.Errorf("the idea is %+v, %v", i, err)
	}
	must(t, s.DropIdea(first.ID))
	if err := s.EditIdea(first.ID, "x", nil, ""); !errors.Is(err, ErrState) {
		t.Errorf("editing a dropped idea = %v", err)
	}
	if got := texts(); got != "second" {
		t.Errorf("with one dropped, the ideas are %s", got)
	}
	must(t, s.RestoreIdea(first.ID))
	made := ownIssue(t, s, OwnIssue{Title: "Second", Idea: second.ID, Files: second.Files})
	if i, _ := s.GetIdea(second.ID); i.State != IdeaIssue || i.Issue != made.Ref {
		t.Errorf("the idea made an issue is %s, of %q", i.State, i.Issue)
	}
	if _, err := s.AddOwnIssue(OwnIssue{Title: "Again", Project: "Bloom", Idea: second.ID}, nil, nil); !errors.Is(err, ErrState) {
		t.Errorf("making it an issue again = %v", err)
	}
	if next := ownIssue(t, s, OwnIssue{Title: "Next"}); next.Ref != "BLO-2" {
		t.Errorf("a refused issue took a number: the next is %s", next.Ref)
	}
	if err := s.DropIdea(second.ID); !errors.Is(err, ErrState) {
		t.Errorf("dropping an idea that is an issue = %v", err)
	}
}

func TestAnIssueIsKeptWholeEditedDroppedAndTakenBack(t *testing.T) {
	s, _ := open(t)
	asked := OwnIssue{Title: " Gift cards ", Text: "As said", Files: []Capture{{ID: "f1-a.png", Name: "a.png", Type: "image/png", Size: 3}}, Priority: 2,
		Labels: []string{"shop", " shop ", ""}, Definition: Definition{Why: "They ask for it", What: []string{"Sell them", " "},
			DoneWhen: []Point{{"One can be bought", "a test"}}, Out: []string{"Refunds"}, Decided: []Decision{{"They do not expire", ByPerson}, {"Codes of 12 letters", ByAgent}}},
		Start: Auto, Machine: "workstation", Placed: true}
	i := ownIssue(t, s, asked)
	if i.Title != "Gift cards" || i.Text != "As said" || len(i.Files) != 1 || i.Priority != 2 || !slices.Equal(i.Labels, []string{"shop"}) || i.Start != Auto ||
		i.Machine != "workstation" || !i.Placed || i.State != IssueOpen || i.Task != "" || !slices.Equal(i.Definition.What, []string{"Sell them"}) ||
		!slices.Equal(i.Definition.Decided, asked.Definition.Decided) || !i.Definition.Whole() {
		t.Errorf("the issue is %+v", i)
	}
	if all, _ := s.List(10); len(all) != 0 {
		t.Errorf("an issue that has not started has the task %+v", all)
	}
	i.Title, i.Definition.Decided = "Gift vouchers", nil
	must(t, s.EditOwnIssue(i))
	if got, _ := s.GetOwnIssue("blo-1"); got.Title != "Gift vouchers" || got.Definition.Decided != nil {
		t.Errorf("once edited it is %+v", got)
	}
	for why, bad := range map[string]func(*OwnIssue){
		"no title":          func(i *OwnIssue) { i.Title = "" },
		"no such priority":  func(i *OwnIssue) { i.Priority = 5 },
		"a point unproven":  func(i *OwnIssue) { i.Definition.DoneWhen = []Point{{Point: "x"}} },
		"nobody decided it": func(i *OwnIssue) { i.Definition.Decided = []Decision{{What: "x"}} },
		"after itself":      func(i *OwnIssue) { i.After = []string{i.Ref} },
		"after nothing":     func(i *OwnIssue) { i.After = []string{"ENG-12"} },
	} {
		wrong := i
		if bad(&wrong); s.EditOwnIssue(wrong) == nil {
			t.Errorf("an issue with %s was kept", why)
		}
	}
	must(t, s.DropOwnIssue(i.Ref))
	if err := s.EditOwnIssue(i); !errors.Is(err, ErrState) || issueState(t, s, i.Ref) != IssueDropped {
		t.Errorf("editing a dropped issue = %v", err)
	}
	if next := ownIssue(t, s, OwnIssue{Title: "Next"}); next.Ref != "BLO-2" {
		t.Errorf("the number of a dropped issue was given again: %s", next.Ref)
	}
	must(t, s.RestoreOwnIssue(i.Ref, nil))
	if issueState(t, s, i.Ref) != IssueOpen {
		t.Error("the issue taken back is not open")
	}
}

func waitingOrder(t *testing.T, s *Store) string {
	t.Helper()
	all, err := waitingInOrder(s.read, nil)
	must(t, err)
	var out []string
	for _, w := range all {
		name := w.key
		if !w.issue {
			task, _ := s.Glance(w.key)
			name = task.Text
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

func TestTheTasksOfTheBacklogAndTheIssuesAreInOneOrder(t *testing.T) {
	s, _ := open(t)
	add := func(text string) Task {
		t.Helper()
		task, err := s.Add(Task{Source: "/src", Text: text, State: Backlog})
		must(t, err)
		return task
	}
	one, two := add("one"), add("two")
	ownIssue(t, s, OwnIssue{Title: "none"})
	ownIssue(t, s, OwnIssue{Title: "low", Priority: 4})
	ownIssue(t, s, OwnIssue{Title: "urgent", Priority: 1})
	ownIssue(t, s, OwnIssue{Title: "low too", Priority: 4})
	ownIssue(t, s, OwnIssue{Title: "high", Priority: 2})
	if got := waitingOrder(t, s); got != "BLO-3 BLO-5 BLO-2 BLO-4 one two BLO-1" {
		t.Errorf("each behind those of its priority, they are %s", got)
	}
	add("three")
	must(t, s.MoveWaiting("blo-1", 0))
	must(t, s.MoveWaiting(two.ID, 1))
	if got := waitingOrder(t, s); got != "BLO-1 two BLO-3 BLO-5 BLO-2 BLO-4 one three" {
		t.Errorf("once moved they are %s", got)
	}
	// Move counts only the tasks, as those who call it do.
	must(t, s.Move(one.ID, 0))
	if got := waitingOrder(t, s); got != "BLO-1 one two BLO-3 BLO-5 BLO-2 BLO-4 three" {
		t.Errorf("with a task moved among the tasks they are %s", got)
	}
	must(t, s.DropOwnIssue("BLO-3"))
	must(t, s.RestoreOwnIssue("BLO-3", map[string]int{one.ID: 1}))
	if got := waitingOrder(t, s); got != "BLO-1 one BLO-3 two BLO-5 BLO-2 BLO-4 three" {
		t.Errorf("one taken back goes behind the urgent task: %s", got)
	}
	if err := s.MoveWaiting("BLO-9", 0); err == nil {
		t.Error("an issue there is not was moved")
	}
}

func TestTheLettersAreOfOneProjectAlone(t *testing.T) {
	s, _ := open(t)
	ref := func(project string, taken ...string) string {
		t.Helper()
		i, err := s.AddOwnIssue(OwnIssue{Title: "x", Project: project}, taken, nil)
		must(t, err)
		return i.Ref
	}
	if got := ref("Bloom"); got != "BLO-1" {
		t.Errorf("Bloom's first is %s", got)
	}
	if got := ref("blog"); got != "BLG-1" {
		t.Errorf("blog's first is %s, with BLO taken", got)
	}
	if got := ref("engine", "ENG", "ENI"); got != "ENN-1" {
		t.Errorf("engine's first is %s, with the teams ENG and ENI in Linear", got)
	}
	if got := ref("Ñu"); got != "NUA-1" {
		t.Errorf("Ñu's first is %s", got)
	}
	if got := ref("42"); got != "AAA-1" {
		t.Errorf("42's first is %s", got)
	}
	must(t, s.KnowProject("Bloom", []string{"/code/bloom"}))
	idea, err := s.AddIdea(Idea{Text: "x", Project: "Bloom"})
	must(t, err)
	must(t, s.FollowProjects(map[string][]string{"Flower": {"/code/bloom"}, "blog": {"/code/blog"}}))
	if got := ref("Flower"); got != "BLO-2" {
		t.Errorf("once Bloom is called Flower its next is %s", got)
	}
	if i, _ := s.GetOwnIssue("BLO-1"); i.Project != "Flower" {
		t.Errorf("its issue is of %s", i.Project)
	}
	if i, _ := s.GetIdea(idea.ID); i.Project != "Flower" {
		t.Errorf("its idea is of %s", i.Project)
	}
}

// started is an issue with its task, which runs.
func started(t *testing.T, s *Store, wantsPR bool) (OwnIssue, Task) {
	t.Helper()
	i := ownIssue(t, s, OwnIssue{Title: "x", Files: []Capture{{ID: "f1-a.png", Name: "a.png"}}, Start: Auto})
	task, err := s.StartOwnIssue(i, Task{Source: i.Source, Text: "x", WantsPR: wantsPR})
	must(t, err)
	if got, err := s.Get(task.ID); err != nil || got.State != Queued || got.OwnIssue != i.Ref || got.Issue != "" || !slices.Equal(got.Files, i.Files) {
		t.Fatalf("the task of the issue is %+v, %v", got, err)
	}
	must(t, s.Start(task.ID))
	return i, task
}

// withPull gives a task that ended its pull request, as it stands.
func withPull(t *testing.T, s *Store, task Task, state string, merged bool) {
	t.Helper()
	must(t, s.SetPR(task.ID, 7, "https://github.com/acme/api/pull/7"))
	p := github.Pull{Number: 7, State: state, URL: "https://github.com/acme/api/pull/7"}
	if merged {
		at := time.Now()
		p.Merged = &at
	}
	must(t, s.SavePull(Pull{Repo: "acme/api", TaskID: task.ID, Pull: p}))
}

func TestAnIssueRunsFromWhenItStarts(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, true)
	if got := issueState(t, s, i.Ref); got != IssueRunning {
		t.Errorf("once started the issue is %s", got)
	}
	if err := s.DropOwnIssue(i.Ref); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), task.ID) {
		t.Errorf("dropping an issue under way = %v, want its task named", err)
	}
	now, _ := s.GetOwnIssue(i.Ref)
	for _, read := range []OwnIssue{i, now} {
		if _, err := s.StartOwnIssue(read, Task{Source: i.Source, Text: "x"}); !errors.Is(err, ErrState) {
			t.Errorf("starting it again = %v", err)
		}
	}
	if all, _ := s.List(10); len(all) != 1 {
		t.Errorf("the issue has %d tasks", len(all))
	}
}

func TestAnIssueIsDoneOnceItsPullRequestMerges(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, true)
	must(t, s.Finish(task.ID, Done, nil, ""))
	if got := issueState(t, s, i.Ref); got != IssueRunning {
		t.Errorf("with its pull request to open the issue is %s", got)
	}
	withPull(t, s, task, "open", false)
	if got := issueState(t, s, i.Ref); got != IssueRunning {
		t.Errorf("with its pull request open the issue is %s", got)
	}
	withPull(t, s, task, "closed", true)
	if got := issueState(t, s, i.Ref); got != IssueDone {
		t.Errorf("with its pull request merged the issue is %s", got)
	}
	must(t, s.Delete(task.ID))
	if got := issueState(t, s, i.Ref); got != IssueDone {
		t.Errorf("once its task is removed the issue is %s", got)
	}
}

func TestAnIssueIsOpenAgainOnceItsPullRequestClosesAndMayHaveAnotherTask(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, true)
	must(t, s.Finish(task.ID, Done, nil, ""))
	withPull(t, s, task, "closed", false)
	i, err := s.GetOwnIssue(i.Ref)
	if err != nil || i.State != IssueOpen || i.StartsAlone(true) {
		t.Errorf("with its pull request closed the issue is %s, and starts alone = %v, %v", i.State, i.StartsAlone(true), err)
	}
	next, err := s.StartOwnIssue(i, Task{Source: i.Source, Text: "x", WantsPR: true})
	must(t, err)
	if got, _ := s.GetOwnIssue(i.Ref); got.State != IssueRunning || got.Task != next.ID {
		t.Errorf("with another task the issue is %s, of %s", got.State, got.Task)
	}
	if err := s.Answer(task.ID, "go on"); err == nil {
		t.Error("the first task went on while the second does")
	}
}

func TestAnIssueIsOpenAgainOnceItsTaskIsCancelled(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, true)
	must(t, s.Finish(task.ID, Cancelled, nil, ""))
	if got := issueState(t, s, i.Ref); got != IssueOpen {
		t.Errorf("with its task cancelled the issue is %s", got)
	}
	must(t, s.DropOwnIssue(i.Ref))
	if err := s.Answer(task.ID, "go on"); err == nil {
		t.Error("the task of a dropped issue went on")
	}
}

func TestAnIssueWhoseTaskDidNotWorkOutIsDroppedOnceThatIsCancelled(t *testing.T) {
	s, _ := open(t)
	for _, state := range []State{Failed, NotDone, NeedsHuman, Waiting} {
		i, task := started(t, s, true)
		must(t, s.Finish(task.ID, state, nil, "it broke"))
		if err := s.DropOwnIssue(i.Ref); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), "once that task is cancelled") {
			t.Errorf("dropping it with its task %s = %v", state, err)
		}
		if stopping, err := s.Cancel(task.ID, Stop{By: StopByUser, Reason: "not worth it"}); err != nil || stopping {
			t.Errorf("cancelling its task, %s = %v, %v", state, stopping, err)
		}
		if got, _ := s.Get(task.ID); got.State != Cancelled || got.Stopped == nil || got.Stopped.Reason != "not worth it" {
			t.Errorf("its task, %s, is now %s, stopped by %+v", state, got.State, got.Stopped)
		}
		now, err := s.GetOwnIssue(i.Ref)
		if err != nil || now.State != IssueOpen || now.StartsAlone(true) {
			t.Errorf("once its task, %s, is cancelled the issue is %s, %v", state, now.State, err)
		}
		now.Title = "said better"
		must(t, s.EditOwnIssue(now))
		must(t, s.DropOwnIssue(i.Ref))
		if got := issueState(t, s, i.Ref); got != IssueDropped {
			t.Errorf("dropped, the issue is %s", got)
		}
	}
	plain, err := s.Add(Task{Source: "/src", Text: "of no issue"})
	must(t, err)
	must(t, s.Start(plain.ID))
	must(t, s.Finish(plain.ID, Failed, nil, "it broke"))
	if _, err := s.Cancel(plain.ID, Stop{By: StopByUser}); err == nil || !strings.Contains(err.Error(), "it has ended") {
		t.Errorf("cancelling a failed task of no issue = %v", err)
	}
}

func TestAnIssueWhoseTaskIsDoneSaysWhatDroppingItTakes(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, true)
	must(t, s.Finish(task.ID, Done, nil, ""))
	if err := s.DropOwnIssue(i.Ref); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), "is removed") {
		t.Errorf("dropping it with no pull request yet = %v", err)
	}
	withPull(t, s, task, "open", false)
	if err := s.DropOwnIssue(i.Ref); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), "its pull request, https://github.com/acme/api/pull/7, closes") {
		t.Errorf("dropping it with its pull request open = %v", err)
	}
	if _, err := s.Cancel(task.ID, Stop{By: StopByUser}); err == nil {
		t.Error("a done task was cancelled")
	}
	withPull(t, s, task, "closed", false)
	must(t, s.DropOwnIssue(i.Ref))
	i, task = started(t, s, true)
	must(t, s.Finish(task.ID, Done, nil, ""))
	must(t, s.Delete(task.ID))
	must(t, s.DropOwnIssue(i.Ref))
}

func TestAnIssueRunsWhileItsTaskFailedAndOnceItGoesOn(t *testing.T) {
	s, _ := open(t)
	for _, state := range []State{Failed, NotDone, NeedsHuman, Waiting} {
		i, task := started(t, s, true)
		must(t, s.Finish(task.ID, state, nil, "it broke"))
		if got := issueState(t, s, i.Ref); got != IssueRunning {
			t.Errorf("with its task %s the issue is %s", state, got)
		}
		must(t, s.Answer(task.ID, "go on"))
		if got := issueState(t, s, i.Ref); got != IssueRunning {
			t.Errorf("once its task goes on the issue is %s", got)
		}
	}
	i, task := started(t, s, true)
	must(t, s.Finish(task.ID, Cancelled, nil, ""))
	must(t, s.Answer(task.ID, "go on"))
	if got := issueState(t, s, i.Ref); got != IssueRunning {
		t.Errorf("once its cancelled task goes on the issue is %s", got)
	}
}

func TestAnIssueIsDoneOnceItsTaskEndsWellWithoutAPullRequest(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, false)
	must(t, s.Finish(task.ID, Done, nil, ""))
	if got := issueState(t, s, i.Ref); got != IssueDone {
		t.Errorf("with its task done and no pull request to open the issue is %s", got)
	}
	if err := s.DropOwnIssue(i.Ref); !errors.Is(err, ErrState) {
		t.Errorf("dropping an issue that is done = %v", err)
	}
}

func TestATaskAskedAgainTakesTheIssueOnlyFromOneThatEnded(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, true)
	task, _ = s.Get(task.ID)
	copied, err := s.Add(s.Again(task))
	if err != nil || copied.OwnIssue != "" {
		t.Errorf("the copy of a task that runs is of %q, %v", copied.OwnIssue, err)
	}
	must(t, s.Finish(task.ID, Failed, nil, "it broke"))
	copied, err = s.Add(s.Again(task))
	if got, _ := s.GetOwnIssue(i.Ref); err != nil || copied.OwnIssue != i.Ref || got.Task != copied.ID || got.State != IssueRunning {
		t.Errorf("the copy of a task that failed is of %q, and the issue has %s, %s: %v", copied.OwnIssue, got.Task, got.State, err)
	}
}

func TestAnIssueWhoseTaskGoesOnMeanwhileNeverGetsAnother(t *testing.T) {
	s, _ := open(t)
	i, task := started(t, s, true)
	must(t, s.Finish(task.ID, Cancelled, nil, ""))
	read, err := s.GetOwnIssue(i.Ref)
	must(t, err)
	if read.State != IssueOpen {
		t.Fatalf("with its task cancelled the issue is %s", read.State)
	}
	must(t, s.Answer(task.ID, "go on"))
	if _, err := s.StartOwnIssue(read, Task{Source: i.Source, Text: "x"}); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), task.ID) {
		t.Errorf("starting it as it was read, with its task going on since = %v", err)
	}
	if all, _ := s.List(10); len(all) != 1 {
		t.Errorf("the issue has %d tasks", len(all))
	}
	if got, _ := s.GetOwnIssue(i.Ref); got.Task != task.ID || got.State != IssueRunning {
		t.Errorf("the issue is %s, of %s", got.State, got.Task)
	}
}

func TestAnIssueIsNotDroppedWhileItsTaskGoesOn(t *testing.T) {
	s, _ := open(t)
	for range 25 {
		i, task := started(t, s, true)
		must(t, s.Finish(task.ID, Cancelled, nil, ""))
		var dropped, went error
		var both sync.WaitGroup
		both.Go(func() { dropped = s.DropOwnIssue(i.Ref) })
		both.Go(func() { went = s.Answer(task.ID, "go on") })
		both.Wait()
		if (dropped == nil) == (went == nil) {
			t.Fatalf("dropping it = %v, and its task going on = %v: want just one", dropped, went)
		}
	}
}

func TestAnIssueFollowsThePullRequestOfATaskThatWasRemoved(t *testing.T) {
	s, _ := open(t)
	for k, merged := range []bool{true, false} {
		i, task := started(t, s, true)
		must(t, s.Finish(task.ID, Done, nil, ""))
		p := github.Pull{Number: 7 + k, State: "open", URL: fmt.Sprintf("https://github.com/acme/api/pull/%d", 7+k)}
		must(t, s.SetPR(task.ID, p.Number, p.URL))
		must(t, s.SavePull(Pull{Repo: "acme/api", TaskID: task.ID, Pull: p}))
		must(t, s.Delete(task.ID))
		now, err := s.GetOwnIssue(i.Ref)
		if err != nil || now.State != IssueRunning {
			t.Fatalf("with its task removed and the pull request open the issue is %s, %v", now.State, err)
		}
		if _, err := s.StartOwnIssue(now, Task{Source: i.Source, Text: "x"}); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), p.URL) {
			t.Errorf("starting it again = %v, want its pull request named", err)
		}
		if err := s.DropOwnIssue(i.Ref); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), p.URL) {
			t.Errorf("dropping it = %v, want its pull request named", err)
		}
		if p.State = "closed"; merged {
			at := time.Now()
			p.Merged = &at
		}
		must(t, s.SavePull(Pull{Repo: "acme/api", TaskID: task.ID, Pull: p}))
		if want, got := map[bool]IssueState{true: IssueDone, false: IssueOpen}[merged], issueState(t, s, i.Ref); got != want {
			t.Errorf("once the pull request closes, merged %v, the issue is %s, want %s", merged, got, want)
		}
	}
	// One started again has nothing left of the pull request that closed.
	i, _ := s.GetOwnIssue("BLO-2")
	next, err := s.StartOwnIssue(i, Task{Source: i.Source, Text: "x"})
	must(t, err)
	must(t, s.Finish(next.ID, Failed, nil, "it broke"))
	must(t, s.Delete(next.ID))
	if got := issueState(t, s, i.Ref); got != IssueOpen {
		t.Errorf("with its second task removed the issue is %s", got)
	}
}
