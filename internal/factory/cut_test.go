package factory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// A task whose computer stopped once its reviewer had approved its last round, as kamar wrote its pull request, goes
// on only to finish: no round of its agent runs again, and nothing it did is judged anew. One cut while its reviewer
// judged goes on with a round.
func TestATaskCutOnceItsReviewerApprovedGoesOnOnlyToFinish(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, true)
	task := Task{Source: src, Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Rounds) != 1 || r.Description == "" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	calls := strings.TrimSpace(fk.get(t, "count"))
	// What the server kept of it: its round approved, its pull request not written yet.
	kept := r
	kept.Title, kept.Description, kept.Describe = "", "", nil
	task.Prior, task.Reply = &kept, store.ComputerBack
	again, err := f.Run(context.Background(), task)
	if err != nil || !again.Done() || len(again.Rounds) != 1 || len(again.Commits) != 1 || again.Description == "" {
		t.Fatalf("after going on: %+v, %v", again, err)
	}
	if now := strings.TrimSpace(fk.get(t, "count")); now != next(t, calls) {
		t.Errorf("going on ran claude %s times, not once for the pull request", now)
	}
	if !strings.Contains(fk.get(t, "prompt-"+next(t, calls)), "write the pull request's description") {
		t.Errorf("going on asked %q", fk.get(t, "prompt-"+next(t, calls)))
	}

	// Cut while its reviewer judged: the round kept is cut, with no verdict, and its agent goes on with it.
	judging := kept
	judging.Rounds = slices.Clone(kept.Rounds)
	judging.Rounds[0].Cut, judging.Rounds[0].Review = true, nil
	task.Prior = &judging
	cut, err := f.Run(context.Background(), task)
	if err != nil || len(cut.Rounds) != 2 || cut.Rounds[1].Told != store.ComputerBack || cut.Rounds[1].Review == nil {
		t.Fatalf("after going on from the review: %+v, %v", cut, err)
	}
}

func next(t *testing.T, n string) string {
	t.Helper()
	var i int
	if err := json.Unmarshal([]byte(n), &i); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(i + 1)
	return string(b)
}

// The decision kamar has a cut task wait on, which the store writes without knowing the factory, is one the factory
// reads: good, with options the user's choice acts on; as the factory's own decisions, it asks nothing of the agent's,
// so that the agent hears the user's choice as how to go on, not as an answer.
func TestTheDecisionOfACutTaskIsOneTheFactoryReads(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cut := func(task store.Task, report string) Report {
		t.Helper()
		if got, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok || got.ID != task.ID {
			t.Fatalf("the laptop claimed %+v, %v, %v", got, ok, err)
		}
		if err := s.Progress(task.ID, json.RawMessage(report)); err != nil {
			t.Fatal(err)
		}
		if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
		got, _ := s.Get(task.ID)
		var r Report
		if got.State == store.Queued && len(got.Report) == 0 {
			// It starts anew.
			return r
		}
		if err := json.Unmarshal(got.Report, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	made, _ := json.Marshal(Report{Plan: &Plan{Verdict: PlanReady, Text: "Do it"}})
	for _, tc := range []struct {
		name, report string
		times        int
		do           []string
	}{
		{"cut twice in a round", `{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`, 2,
			[]string{DoGoOn, DoLook, DoCancel}},
		{"cut before its agent started", `{"Worktree":{"Dir":"/w/y"}}`, 2, []string{DoLook, DoCancel}},
		{"cut once its planner made its task", string(made), 1, []string{DoLook, DoCancel}},
		{"cut with its worktree gone", `{"Worktree":{"Dir":"/w/z"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}],` +
			`"Lost":"its worktree, /w/z, is gone from the computer that ran it"}`, 2, []string{DoLook, DoCancel}},
	} {
		task, _ := s.Add(store.Task{Source: "/code/api", Text: tc.name, Machine: "laptop"})
		var r Report
		for range tc.times {
			r = cut(task, tc.report)
		}
		if !r.NeedsHuman || r.Decision == nil {
			t.Fatalf("%s: the task waits with %+v", tc.name, r)
		}
		var do []string
		for _, o := range r.Decision.Options {
			do = append(do, o.Do)
		}
		if err := r.Decision.Valid(); err != nil || r.Question != "" || !slices.Equal(do, tc.do) {
			t.Errorf("%s: the decision %+v, %v", tc.name, *r.Decision, err)
		}
		if tc.do[0] == DoGoOn && !strings.HasPrefix(r.Decision.Chosen(1, ""), "The user chose: Go on where it was\n\n"+store.CutGoOn) {
			t.Errorf("%s: going on, its agent hears %q", tc.name, r.Decision.Chosen(1, ""))
		}
	}
}

// What the user told a done task, its reviewer approved, is not lost when its computer stops before any round heard
// it: kamar has it go on told it again, and its agent works on it, instead of only writing its pull request again.
func TestWhatADoneTaskWasToldIsNotLostWhenItsComputerStopsBeforeHearingIt(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
	if err != nil || !r.Done() || len(r.Rounds) != 1 || !r.approvedAsIs() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	done, _ := json.Marshal(r)

	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	task, _ := s.Add(store.Task{Source: src, Text: "Add work.txt", Machine: "laptop"})
	if _, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok {
		t.Fatalf("claiming it: %v, %v", ok, err)
	}
	if err := s.Finish(task.ID, store.Done, done, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(task.ID, "Rename the flag to --dry"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok {
		t.Fatalf("claiming it again: %v, %v", ok, err)
	}
	// Its computer shuts down as its run fetches the base, before its agent starts: the run ends with the report it had.
	if err := s.Finish(task.ID, store.Cancelled, done, reason.WorkerStopped.Text("name", "laptop")); err != nil {
		t.Fatal(err)
	}
	queued, _ := s.Get(task.ID)
	if queued.State != store.Queued || !strings.HasPrefix(queued.Reply, store.ComputerBack) || !strings.Contains(queued.Reply, "Rename the flag to --dry") {
		t.Fatalf("the cut task is %s, told %q", queued.State, queued.Reply)
	}

	calls := strings.TrimSpace(fk.get(t, "count"))
	again, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Prior: &r, Reply: queued.Reply})
	if err != nil || len(again.Rounds) != 2 || !strings.Contains(again.Rounds[1].Told, "Rename the flag to --dry") {
		t.Fatalf("after going on: %+v, %v", again, err)
	}
	if prompt := fk.get(t, "prompt-"+next(t, calls)); !strings.Contains(prompt, "Rename the flag to --dry") {
		t.Errorf("its agent went on with %q", prompt)
	}
}
