package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// A task whose computer stopped once its reviewer had approved its last round, as kamar wrote its pull request, goes
// on only to finish: no round of its agent runs again, and nothing it did is judged anew. One cut while its reviewer
// judged goes on with a round.
func TestATaskCutOnceItsReviewerApprovedGoesOnOnlyToFinish(t *testing.T) {
	t.Parallel()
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

// cutIn runs a task whose computer stops as its agent starts on the round of that number.
func cutIn(t *testing.T, f Factory, task Task, round int) Report {
	t.Helper()
	ctx, cut := context.WithCancelCause(context.Background())
	defer cut(nil)
	task.Progress = func(r Report) {
		if last := r.Last(); last.Cut && last.Number == round {
			cut(ErrCut)
		}
	}
	r, err := f.Run(ctx, task)
	if err == nil || len(r.Rounds) != round || !r.Last().Cut || r.NeedsHuman {
		t.Fatalf("cut in round %d: %d rounds, the last cut %v, %q, %v", round, len(r.Rounds), r.Last().Cut, r.Why, err)
	}
	return r
}

// A task cut in its last round goes on with that round, not with as many as a new run has, and whatever stops it then
// counts the rounds before the cut too.
func TestATaskCutInItsLastRoundHasOnlyThatOneLeft(t *testing.T) {
	t.Parallel()
	const text = "Add work.txt"
	for _, tc := range []struct {
		name, text string
		gates      []gates.Gate
		why        string
		question   string
	}{
		{name: "the reviewer", text: text, why: "the reviewer still finds problems after 3 rounds: ",
			question: "The reviewer still finds problems after 3 rounds."},
		{name: "the gates", text: text, gates: []gates.Gate{{Name: "lint", Command: "false"}},
			why: "the gates still fail after 3 rounds: lint", question: "The gates still fail after 3 rounds."},
		{name: "the evidence map", text: text + "\n\nDone when:\n1. It has a line.\n", why: "the evidence map still lacks proofs after 3 rounds: "},
		{name: "the work map", text: text + "\n\nWhat to do:\n1. Write a line.\n", why: "the work map still lacks points after 3 rounds: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "major-when", text)
			f := roundsOf(t, fk, 3)
			task := Task{Source: source(t), Text: tc.text, Gates: tc.gates}
			cut := cutIn(t, f, task, 3)
			task.Prior, task.Reply = &cut, store.ComputerBack
			r, err := f.Run(context.Background(), task)
			if err != nil || len(r.Rounds) != 4 || !r.NeedsHuman || !strings.HasPrefix(r.Why, tc.why) {
				t.Fatalf("after going on, %d rounds, %q, %v", len(r.Rounds), r.Why, err)
			}
			if tc.question != "" && (r.Decision == nil || !strings.HasPrefix(r.Decision.Question, tc.question)) {
				t.Errorf("the decision is %+v", r.Decision)
			}
		})
	}
}

// A task whose computer stops in one round after another, as a spot machine the cloud keeps taking back, and that kamar
// has go on each time, still reaches its limit and waits for a person.
func TestATaskCutRoundAfterRoundStillReachesItsLimit(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "major-when", "Add work.txt")
	f := roundsOf(t, fk, 3)
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	queued, err := s.Add(store.Task{Source: source(t), Text: "Add work.txt", Machine: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	const most = 6
	for run := 1; run <= most; run++ {
		got, ok, err := s.ClaimFor("laptop", "dev-laptop")
		if err != nil || !ok || got.ID != queued.ID {
			t.Fatalf("run %d claimed %+v, %v, %v", run, got, ok, err)
		}
		task := Task{ID: got.ID, Source: got.Source, Text: got.Text, Reply: got.Reply}
		if len(got.Report) > 0 {
			task.Prior = &Report{}
			if err := json.Unmarshal(got.Report, task.Prior); err != nil {
				t.Fatal(err)
			}
		}
		// Each run ends the round it goes on with, and its computer stops in the next.
		ctx, cut := context.WithCancelCause(context.Background())
		task.Progress = func(r Report) {
			if last := r.Last(); last.Cut && last.Number == 2*run {
				cut(ErrCut)
			}
		}
		r, err := f.Run(ctx, task)
		cut(nil)
		report, _ := json.Marshal(r)
		if r.NeedsHuman {
			if err != nil || run != 3 || len(r.Rounds) != 5 || !strings.HasPrefix(r.Why, "the reviewer still finds problems after 3 rounds") {
				t.Errorf("run %d stopped with %d rounds, %q, %v", run, len(r.Rounds), r.Why, err)
			}
			return
		}
		if err == nil || !r.Last().Cut {
			t.Fatalf("run %d was not cut: %d rounds, %v", run, len(r.Rounds), err)
		}
		if err := s.Finish(got.ID, store.Cancelled, report, reason.WorkerStopped.Text("name", "laptop")); err != nil {
			t.Fatal(err)
		}
		if now, _ := s.Get(got.ID); now.State != store.Queued || now.Reply != store.ComputerBack {
			t.Fatalf("after run %d the task is %s, told %q", run, now.State, now.Reply)
		}
	}
	t.Errorf("after %d runs cut one after another, the task still goes on", most)
}

// What a person answers once the rounds ran out gives the task all its rounds again, and a cut after that goes on with
// what is left of those, without counting the ones before the answer.
func TestAnAnswerAfterTheLimitGivesATaskAllItsRoundsAgain(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "major-when", "Add work.txt")
	f := roundsOf(t, fk, 3)
	task := Task{Source: source(t), Text: "Add work.txt"}
	cut := cutIn(t, f, task, 3)
	task.Prior, task.Reply = &cut, store.ComputerBack
	const why = "the reviewer still finds problems after 3 rounds"
	goesOn := func(from Report, reply string, rounds int) Report {
		t.Helper()
		task.Prior, task.Reply = &from, reply
		r, err := f.Run(context.Background(), task)
		if err != nil || !r.NeedsHuman || len(r.Rounds)-len(from.Rounds) != rounds || !strings.HasPrefix(r.Why, why) {
			t.Fatalf("told %.40q, %d rounds more, not %d: %q, %v", reply, len(r.Rounds)-len(from.Rounds), rounds, r.Why, err)
		}
		return r
	}
	stopped := goesOn(cut, store.ComputerBack, 1)
	answer := stopped.Decision.Chosen(1, "")
	stopped = goesOn(stopped, answer, 3)

	// Its computer stops in the second round since the answer: two are left.
	task.Prior, task.Reply = &stopped, answer
	stopped = goesOn(cutIn(t, f, task, len(stopped.Rounds)+2), store.ComputerBack, 2)

	// Or before any round hears the answer, which kamar tells it again: all of them are.
	goesOn(stopped, store.ComputerBack+"\n\n"+unfinishedBefore+"\n\n"+answer, 3)
}

// A cut changes nothing of how far a task goes: cut at the minor findings, at the fix of what they broke or at a report
// written anew, it has the same rounds, whole, and ends the same as without the cut.
func TestACutLeavesATaskWithTheRoundsItHad(t *testing.T) {
	t.Parallel()
	unreadable := `Verdict: unknown\n\nNo logs.\nQUESTION FOR THE USER\n` +
		`{\"question\": \"Which logs?\", \"options\": [{\"label\": \"prod\"}, {\"label\": \"staging\"}], \"recommended\": 1}`
	// outcome is what the task's whole rounds were and how it ended.
	outcome := func(f Factory, task Task, r Report) string {
		var b strings.Builder
		for _, rd := range r.Rounds {
			if !rd.Cut {
				fmt.Fprintf(&b, "minors %v, unread %v, reviewed %v; ", rd.Minors, rd.Unread, rd.Review != nil)
			}
		}
		fmt.Fprintf(&b, "done %v, %q", r.Done(), r.Why)
		if r.Decision != nil {
			fmt.Fprintf(&b, ", %q", r.Decision.Question)
		}
		for line := range strings.Lines(f.PullRequest(r, task, false).Body) {
			if strings.HasPrefix(line, "Still open after") {
				b.WriteString(", " + strings.TrimSpace(line))
			}
		}
		return b.String()
	}
	for _, tc := range []struct {
		name     string
		verdicts []string
		says     []string
		cuts     []int
		ends     string
	}{
		{name: "the fix of the minor findings is approved", verdicts: []string{"major", "minor", "major"}, cuts: []int{3, 4}, ends: `done true, ""`},
		{name: "it is not", verdicts: []string{"major", "minor", "major", "major"}, cuts: []int{3, 4},
			ends: "the reviewer still finds problems after 2 rounds"},
		{name: "approved in the first round", verdicts: []string{"minor", "major", "major", "major"}, cuts: []int{2, 3, 4},
			ends: "the reviewer still finds problems after 2 rounds"},
		{name: "minor findings without end", verdicts: []string{"minor", "minor", "minor", "minor", "minor", "minor"}, cuts: []int{2, 4},
			ends: "Still open after 3 rounds at the minor findings"},
		{name: "a decision kamar cannot read", verdicts: []string{"major", "major", "major"}, says: []string{unreadable, unreadable}, cuts: []int{2, 3},
			ends: "the reviewer still finds problems after 2 rounds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			run := func(cut int) string {
				fk := newFake(t)
				for i, v := range tc.verdicts {
					if v == "major" {
						// A finding that comes back would stop the task before its limit.
						v = newMajor(i + 1)
					}
					fk.set(t, fmt.Sprintf("verdict-%d", i+1), v)
				}
				for i, s := range tc.says {
					fk.set(t, fmt.Sprintf("says-%d", i+1), s)
				}
				f, task := roundsOf(t, fk, 2), Task{Source: source(t), Text: "Add work.txt"}
				if tc.says != nil {
					fk.set(t, "implementer", "true")
					task.ReportOnly, task.Investigates = true, true
				}
				if cut > 0 {
					r := cutIn(t, f, task, cut)
					task.Prior, task.Reply = &r, store.ComputerBack
				}
				r, err := f.Run(context.Background(), task)
				if err != nil {
					t.Fatal(err)
				}
				return outcome(f, task, r)
			}
			whole := run(0)
			if !strings.Contains(whole, tc.ends) {
				t.Fatalf("without a cut: %s", whole)
			}
			for _, n := range tc.cuts {
				if got := run(n); got != whole {
					t.Errorf("cut in round %d:\n%s\nwithout the cut:\n%s", n, got, whole)
				}
			}
		})
	}
}

// A round at the minor findings cut while its reviewer read it goes on with nothing left to change. Its reviewer reads
// what changed since the review that found them, told of them and of the trial that stands, and what it still finds goes
// back only when the round before the cut changed something, as without the cut.
func TestARoundAtTheMinorFindingsThatWasCutIsReviewedFromTheReviewThatFoundThem(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// fixes says the round changed something before it was cut, and before that the report is of before kamar kept
		// what commit a review read.
		fixes, before bool
		rounds        int
	}{
		{name: "it had fixed them", fixes: true, rounds: 4},
		{name: "it had left them", rounds: 3},
		{name: "kamar did not keep what commit was reviewed", before: true, rounds: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "says-1", `Did it.\nVerified: ran it first.`)
			fk.set(t, "verdict-1", "minor")
			if !tc.fixes {
				fk.set(t, "implementer", `if [ ! -f work.txt ]; then echo change > work.txt && git add work.txt && git commit --quiet -m work; fi`)
			}
			f, task := fk.factory(t, true), Task{Source: source(t), Text: "Add work.txt"}
			r, err := f.Run(context.Background(), task)
			if err != nil || len(r.Rounds) != 2 || !r.Rounds[1].Minors || len(r.Rounds[1].Changes) > 0 != tc.fixes {
				t.Fatalf("report = %+v, %v", r, err)
			}
			at := git(t, r.Worktree.Dir, "rev-list", "--reverse", "origin/main..HEAD")[:40]
			if got := r.Rounds[0].Review.Head; got != at {
				t.Errorf("the first review read %s, not %s", got, at)
			}
			r.Rounds[1].Cut, r.Rounds[1].Review = true, nil
			if tc.before {
				r.Rounds[0].Review.Head = ""
			}
			calls, _ := strconv.Atoi(strings.TrimSpace(fk.get(t, "count")))
			fk.set(t, "implementer", "true")
			fk.set(t, "verdict-3", "minor")
			task.Prior, task.Reply = &r, store.ComputerBack
			again, err := f.Run(context.Background(), task)
			if err != nil || !again.Done() || len(again.Rounds) != tc.rounds || !again.Rounds[2].Minors || !again.Last().Minors {
				t.Fatalf("after going on, %d rounds, not %d: %q, %v", len(again.Rounds), tc.rounds, again.Why, err)
			}
			review := fk.get(t, fmt.Sprintf("prompt-%d", calls+2))
			if !strings.Contains(review, "that trial stands for what changed since: ran it first.") {
				t.Errorf("its reviewer was not told of the trial that stands:\n%s", review)
			}
			if since := strings.Contains(review, "git diff "+at+"..HEAD") && strings.Contains(review, "already read this change") &&
				strings.Contains(review, "[minor] work.txt:1: the minor problem"); since == tc.before {
				t.Errorf("its reviewer was asked as:\n%s", review)
			}
			if tc.before && !strings.Contains(review, "git diff origin/main...HEAD") {
				t.Errorf("with no commit to read from, its reviewer was not asked to read it whole:\n%s", review)
			}
		})
	}
}

func TestWhatACutRunHadDoneOfItsRounds(t *testing.T) {
	const back = store.ComputerBack
	unheard := back + "\n\n" + unfinishedBefore + "\n\nRename the flag"
	whole, cut, minors, unread := Round{}, Round{Cut: true}, Round{Minors: true}, Round{Unread: true}
	told := func(rd Round, said string) Round {
		rd.Told = said
		return rd
	}
	type did struct {
		spent, minors int
		unread        bool
	}
	for _, tc := range []struct {
		name   string
		rounds []Round
		reply  string
		want   did
	}{
		{"cut in its first round", []Round{cut}, back, did{}},
		{"cut in its third", []Round{whole, whole, cut}, back, did{spent: 2}},
		{"cut twice", []Round{whole, cut, told(whole, back), cut}, back, did{spent: 2}},
		{"cut after a person's answer", []Round{whole, whole, told(whole, "Rename the flag"), cut}, back, did{spent: 1}},
		{"cut in the round of the answer", []Round{whole, whole, told(cut, "Rename the flag")}, back, did{}},
		{"cut twice after what kamar told it", []Round{whole, told(whole, "Kamar: the CI fails"), cut, told(whole, back), cut}, back, did{spent: 2}},
		{"cut before it heard the answer", []Round{whole, whole, whole}, unheard, did{}},
		{"cut after it heard the answer again", []Round{whole, whole, told(whole, unheard), cut}, back, did{spent: 1}},
		{"cut at the minor findings", []Round{whole, whole, minors, minors, {Cut: true, Minors: true}}, back, did{spent: 1, minors: 2}},
		{"cut at the fix of what they broke", []Round{whole, whole, minors, cut}, back, did{spent: 1, minors: 1}},
		{"cut after that fix", []Round{whole, whole, minors, whole, cut}, back, did{spent: 2, minors: 1}},
		{"cut after an answer to a task at them", []Round{whole, minors, told(whole, "Rename the flag"), cut}, back, did{spent: 1}},
		{"cut at a decision written anew", []Round{whole, unread, cut}, back, did{spent: 1, unread: true}},
		{"cut after it", []Round{unread, whole, cut}, back, did{spent: 1}},
		{"cut at a question written anew at the minor findings", []Round{whole, minors, {Minors: true, Unread: true}, {Cut: true, Minors: true}}, back,
			did{minors: 1, unread: true}},
	} {
		var got did
		if got.spent, got.minors, got.unread = (Report{Rounds: tc.rounds}).soFar(tc.reply); got != tc.want {
			t.Errorf("%s: %+v, not %+v", tc.name, got, tc.want)
		}
	}
}
