package factory

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

const blockerVerdict = `{"summary":"One problem.","findings":[{"file":"work.txt","line":1,"severity":"blocker","problem":"it loses the last line","fix":"keep it"}]}`

func TestABlockerTheSecondReadingDoesNotConfirmBecomesMinorAndCostsNoRound(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", blockerVerdict)
	fk.set(t, "confirm-1", `{"verdicts":[{"finding":1,"stands":false,"why":"work.txt:1 keeps  every line"}]}`)
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 {
		t.Fatalf("report = %+v", r)
	}
	v := r.Rounds[0].Review
	if got := v.Findings[0]; got.Severity != "minor" || got.Was != "blocker" || got.Unconfirmed != "work.txt:1 keeps every line" {
		t.Errorf("the finding ended as %+v", got)
	}
	if v.Confirm == nil || v.Confirm.Agent != "reviewer" || Spent(&r)[v.Confirm] != 0.05 {
		t.Errorf("the second reading was kept as %+v", v.Confirm)
	}
	if _, err := os.Stat(filepath.Join(f.Data, "runs", r.ID, "review-1-confirm.jsonl")); err != nil {
		t.Error(err)
	}
	if p := fk.get(t, "confirm-prompt-1"); !strings.Contains(p, "1. [blocker] work.txt:1: it loses the last line") || !strings.Contains(p, "Add work.txt") {
		t.Errorf("the second reading was asked as:\n%s", p)
	}
	for language, want := range map[string]string{
		"": "One problem.\n\nNot confirmed: a second reading of the code showed that these findings of the reviewer do not hold, and nobody has to fix them.\n\n" +
			"- [minor] work.txt:1: it loses the last line Fix: keep it (found as blocker; work.txt:1 keeps every line)\n",
		"español": "One problem.\n\nSin confirmar: una segunda lectura del código vio que estos hallazgos del revisor no se sostienen, y nadie tiene que arreglarlos.\n\n" +
			"- [minor] work.txt:1: it loses the last line Fix: keep it (era blocker; work.txt:1 keeps every line)\n",
	} {
		if body := prBody(r, Task{Text: "Add work.txt"}, language, "", nil); !strings.Contains(body, want) || strings.Contains(body, "Still open") || strings.Contains(body, "Siguen abiertos") {
			t.Errorf("the pull request in %q says of it:\n%s", language, body)
		}
	}
}

func TestOnlyWhatTheSecondReadingConfirmsStillBlocks(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", `{"summary":"Three.","findings":[`+
		`{"file":"work.txt","severity":"minor","problem":"a typo"},`+
		`{"file":"work.txt","severity":"major","problem":"not so"},`+
		`{"file":"README.md","severity":"blocker","problem":"really broken"}]}`)
	fk.set(t, "confirm-1", `{"verdicts":[{"finding":1,"stands":false,"why":"it is handled"},{"finding":2,"stands":true,"why":"seen"},{"finding":9,"stands":false,"why":"none"}]}`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	fs := r.Rounds[0].Review.Findings
	if fs[0].Unconfirmed != "" || fs[1].Severity != "minor" || fs[1].Was != "major" || fs[2].Severity != "blocker" {
		t.Errorf("findings = %+v", fs)
	}
}

func TestWithoutAVerdictOfTheSecondReadingEveryFindingStands(t *testing.T) {
	t.Parallel()
	for name, verdict := range map[string]string{
		"nothing said": `{"verdicts":[]}`, "no reason": `{"verdicts":[{"finding":1,"stands":false,"why":" "}]}`,
		"no answer": `{"verdicts":[{"finding":1,"why":"unsure"}]}`, "not a verdict": `"x"`,
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "verdict-1", "major")
			fk.set(t, "confirm-1", verdict)
			r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil || len(r.Rounds) != 2 || r.Rounds[0].Review.Approved() {
				t.Errorf("report = %+v, %v", r, err)
			}
		})
	}
}

func TestASecondReadingThatChangesFilesIsUndoneAndNeedsAPerson(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "tamper-confirm", "")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.NeedsHuman || !strings.Contains(r.Why, "reviewer changed files") {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree.Dir, "confirm-tampered.txt")); err == nil {
		t.Error("what it changed is still there")
	}
}

// firstRoundOnly has the implementer change work.txt in its first run and nothing in the next ones.
const firstRoundOnly = `[ -f work.txt ] || { echo one > work.txt && git add work.txt && git commit --quiet -m work; }`

func TestARoundThatChangesNothingForTheReviewerGoesToTheUserWithRoundsLeft(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", firstRoundOnly)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "says-3", `The finding is wrong.\n\nVerified: not run, nothing changed.`)
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.NeedsHuman || len(r.Rounds) != 2 || r.Rounds[1].Review != nil ||
		r.Why != "the reviewer still finds problems and the last round changed nothing: work.txt:1 the major problem" {
		t.Fatalf("report = %+v", r)
	}
	stuckDecision(t, r, "Its agent said: The finding is wrong.", 4)
	if strings.Contains(r.Decision.Context, "Verified") || r.Judged().Number != 1 {
		t.Errorf("the decision says %q, and round %d is the one judged", r.Decision.Context, r.Judged().Number)
	}
	if !r.Publishable() {
		t.Error("its pull request cannot be opened as it is")
	}
	if body := prBody(r, Task{Text: "Add work.txt"}, "", "", nil); !strings.Contains(body, "[major] work.txt:1: the major problem") {
		t.Errorf("the pull request does not carry what the reviewer found:\n%s", body)
	}
}

func TestAQuestionWrittenWrongDoesNotHideThatTheFixChangedNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		// lines is how many the agent writes in work.txt, one each time it runs.
		lines  int
		judged bool
	}{"changed nothing": {1, false}, "changed the code before it asked": {2, true}} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", `[ "$(cat work.txt 2>/dev/null | wc -l)" -ge `+strconv.Itoa(tc.lines)+` ] || { echo one >> work.txt && git add work.txt && git commit --quiet -m work; }`)
			fk.set(t, "verdict-1", "major")
			fk.set(t, "says-3", says("QUESTION FOR THE USER\n"+`{"question": "Which?", "options": [{"label": "A"}], "recommended": 1}`))
			fk.set(t, "says-4", says("The finding is wrong."))
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Rounds) != 3 || !r.Rounds[1].Unread || r.Rounds[2].Unread || (r.Rounds[2].Review != nil) != tc.judged || r.NeedsHuman == tc.judged {
				t.Errorf("needs a person: %v, %s; rounds %+v", r.NeedsHuman, r.Why, r.Rounds)
			}
		})
	}
}

func TestARoundThatChangesNothingForTheGatesGoesToTheUserWithRoundsLeft(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", firstRoundOnly)
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt", Gates: []gates.Gate{{Name: "lint", Command: "false"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.NeedsHuman || len(r.Rounds) != 2 || r.Why != "the gates still fail and the last round changed nothing: lint" {
		t.Fatalf("report = %+v", r)
	}
	stuckDecision(t, r, "Failing: lint.", 3)
}

func TestAFindingThatComesBackGoesToTheUserWithRoundsLeft(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ second, where string }{
		"in the same words":       {"major", "work.txt:1 "},
		"marked as found already": {`{"summary":"Still.","findings":[{"file":"work.txt","line":7,"severity":"major","problem":"said otherwise","again":1}]}`, "work.txt:7 "},
		"now in another file":     {`{"summary":"It moved.","findings":[{"file":"pager.txt","line":3,"severity":"major","problem":"said otherwise","again":1}]}`, "pager.txt:3 "},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "verdict-1", "major")
			fk.set(t, "verdict-2", c.second)
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil {
				t.Fatal(err)
			}
			if !r.NeedsHuman || len(r.Rounds) != 2 || !strings.HasPrefix(r.Why, "the reviewer finds again a problem the agent had a round to fix: "+c.where) {
				t.Fatalf("report = %+v", r)
			}
			stuckDecision(t, r, "Found again: "+c.where, 4)
		})
	}
}

// The reviewer insists on what the second reading had shown wrong, beside a blocker the agent did fix in the same file:
// the agent never heard of it, so it gets its round, and only then does the task stop for it.
func TestAFindingTheAgentWasNeverSentGetsItsRound(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		third  string
		rounds int
		done   bool
	}{
		"which fixes it": {"approve", 3, true},
		"which does not": {`{"summary":"Still.","findings":[{"file":"pager.txt","severity":"major","problem":"no title in the pager either","again":1}]}`, 3, false},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "verdict-1", `{"summary":"Two.","findings":[{"file":"work.txt","severity":"blocker","problem":"it loses the last line"},{"file":"work.txt","severity":"major","problem":"it has no title"}]}`)
			fk.set(t, "confirm-1", `{"verdicts":[{"finding":2,"stands":false,"why":"work.txt:1 is one"}]}`)
			fk.set(t, "verdict-2", `{"summary":"One left.","findings":[{"file":"work.txt","severity":"major","problem":"line 1 is not a title","again":2}]}`)
			fk.set(t, "verdict-3", c.third)
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil || len(r.Rounds) != c.rounds || r.Done() != c.done {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if p := fk.get(t, "prompt-3"); strings.Contains(p, "it has no title") {
				t.Errorf("the agent heard of what was not confirmed:\n%s", p)
			}
			if p := fk.get(t, "prompt-4"); !strings.Contains(p, "1. [blocker] work.txt: it loses the last line\n2. [minor] work.txt: it has no title (Found as major;") {
				t.Errorf("the second reviewer was asked:\n%s", p)
			}
			if p := fk.get(t, "prompt-5"); !strings.Contains(p, "- [major] work.txt: line 1 is not a title") {
				t.Errorf("the agent was not sent what the reviewer insists on:\n%s", p)
			}
			if !c.done {
				stuckDecision(t, r, "Found again: pager.txt no title in the pager either", 4)
			}
		})
	}
}

func TestWhichFindingsTheAgentHadARoundToFix(t *testing.T) {
	major := func(file, problem string, again int) Finding {
		return Finding{File: file, Severity: "major", Problem: problem, Again: again}
	}
	dropped := func(f Finding) Finding {
		f.Was, f.Severity, f.Unconfirmed = f.Severity, "minor", "it is there"
		return f
	}
	round := func(told string, fs ...Finding) Round { return Round{Told: told, Review: &Review{Findings: fs}} }
	title, line := major("a.go", "no title", 0), major("a.go", "loses a line", 0)
	for name, c := range map[string]struct {
		rounds []Round
		want   bool
	}{
		"a new one":                          {[]Round{round("", title), round("", line)}, false},
		"the same words in another file":     {[]Round{round("", title), round("", major("b.go", "no title", 0))}, false},
		"the number of the other one":        {[]Round{round("", dropped(title), line), round("", major("b.go", "no title yet", 1))}, false},
		"its number, in another file":        {[]Round{round("", dropped(title), line), round("", major("b.go", "loses two", 2))}, true},
		"with a round without review":        {[]Round{round("", title), {}, round("", major("b.go", "untitled", 1))}, true},
		"dropped in between, sent before":    {[]Round{round("", title), round("", line, dropped(major("a.go", "untitled", 1))), round("", major("b.go", "nameless", 2))}, true},
		"dropped twice":                      {[]Round{round("", line, dropped(title)), round("", dropped(major("a.go", "untitled", 2))), round("", major("b.go", "nameless", 1))}, false},
		"the user said something else":       {[]Round{round("", title), round("Use tabs.", title)}, false},
		"the user sent it with a note":       {[]Round{round("", title), round("Another round:\n- [major] a.go: no  title\nUse tabs.", title)}, true},
		"it is minor now":                    {[]Round{round("", title), round("", dropped(major("a.go", "no title", 1)))}, false},
		"a number of a list that is shorter": {[]Round{round("", title), round("", major("b.go", "untitled", 4))}, false},
	} {
		if f, got := repeated(c.rounds); got != c.want {
			t.Errorf("%s: repeated = %+v, %v", name, f, got)
		}
	}
	if got := againOf([]Finding{major("a.go", "x", 1), major("a.go", "y", 2), major("a.go", "z", -1)}, &Review{Findings: []Finding{title}}); got[0].Again != 1 || got[1].Again != 0 || got[2].Again != 0 {
		t.Errorf("the numbers kept are %+v", got)
	}
	if got := againOf([]Finding{major("a.go", "x", 1)}, nil); got[0].Again != 0 {
		t.Errorf("without a review before, %+v", got)
	}
}

func TestARoundThatOnlyOwesEvidenceMayChangeNoCode(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", firstRoundOnly)
	fk.set(t, "verdict-1", `{"summary":"No proof.","findings":[{"file":"evidence","severity":"major","problem":"it shows nothing"}]}`)
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || len(r.Rounds) != 2 {
		t.Errorf("report = %+v, %v", r, err)
	}
}

// stuckDecision checks the decision a task stopped with rounds left ends with: a good one, its first option the one
// recommended, another round that carries what is wrong, and as many options as wanted.
func stuckDecision(t *testing.T, r Report, context string, options int) {
	t.Helper()
	d := r.Decision
	if d == nil {
		t.Fatal("it has no decision")
	}
	if err := d.Valid(); err != nil {
		t.Error(err)
	}
	if !strings.HasPrefix(d.Context, context) || len(d.Options) != options || d.Recommended != 1 || d.Options[0].Do != DoLook ||
		d.Options[1].Do != DoGoOn || !strings.Contains(d.Options[1].Say, "\n- ") {
		t.Errorf("decision = %+v", d)
	}
}

// stuckOnce is a task that stopped with rounds left, the reviewer's finding found twice, and its factory.
func stuckOnce(t *testing.T, fk fake) (Factory, Task, Report) {
	t.Helper()
	f := roundsOf(t, fk, 5)
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.NeedsHuman || r.Decision == nil || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	return f, task, r
}

func TestAFindingThatComesBackAfterAnotherRoundTheUserGaveGoesToTheUserAtOnce(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	for _, n := range []string{"1", "2", "3", "4"} {
		fk.set(t, "verdict-"+n, "major")
	}
	f, task, r := stuckOnce(t, fk)
	task.Prior, task.Reply = &r, r.Decision.Chosen(2, "Use the first line.")
	r2, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.NeedsHuman || len(r2.Rounds) != 3 || !strings.HasPrefix(r2.Why, "the reviewer finds again a problem") {
		t.Fatalf("after another round: %+v", r2)
	}
	stuckDecision(t, r2, "Found again: work.txt:", 4)
	// Two rounds and the pull request's description ran before the agent's third.
	if p := fk.get(t, "prompt-7"); !strings.Contains(p, "already read this change and found:\n1. [major] work.txt:1: the major problem") || !strings.Contains(p, "Read the whole change with git diff origin/main...HEAD") {
		t.Errorf("the reviewer of the round the user gave was asked:\n%s", p)
	}
}

func TestAnotherRoundTheUserGaveThatChangesNothingGoesToTheUser(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", firstRoundOnly)
	fk.set(t, "verdict-1", "major")
	f, task, r := stuckOnce(t, fk)
	task.Prior, task.Reply = &r, r.Decision.Chosen(2, "")
	r2, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.NeedsHuman || len(r2.Rounds) != 3 || r2.Rounds[2].Review != nil || !strings.Contains(r2.Why, "the last round changed nothing: work.txt:1") {
		t.Fatalf("after another round: %+v", r2)
	}
	stuckDecision(t, r2, "Its agent said: ", 4)

	// However many rounds change nothing, the review that stands is the one of the code as it is.
	task.Prior, task.Reply = &r2, r2.Decision.Chosen(2, "")
	r4, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if n := r4.Judged().Number; !r4.NeedsHuman || len(r4.Rounds) != 4 || r4.Rounds[3].Review != nil || n != 1 {
		t.Fatalf("after another round more, judged by round %d: %+v", n, r4)
	}

	// Told something else, the agent may change nothing: the reviewer hears what the user said and judges it.
	task.Prior, task.Reply = &r, "The finding is wrong: leave it as it is."
	r3, err := f.Run(context.Background(), task)
	if err != nil || !r3.Done() || len(r3.Rounds) != 3 {
		t.Errorf("after the user's own words: %+v, %v", r3, err)
	}
}

// A reason for leaving a finding is for the reviewer to judge, even when nothing else changed; one it does not take sends
// the task to the user, with rounds left.
func TestAReasonForLeavingAFindingReachesTheReviewerOnce(t *testing.T) {
	t.Parallel()
	for _, held := range []bool{true, false} {
		fk := newFake(t)
		fk.set(t, "implementer", firstRoundOnly)
		fk.set(t, "verdict-1", "major")
		fk.set(t, "says-3", `Changed nothing.\n- work.txt:1: left, since the task asks for that line.`)
		if !held {
			fk.set(t, "verdict-2", `{"summary":"It is still there.","findings":[{"file":"other.txt","severity":"major","problem":"said otherwise","again":1}]}`)
		}
		f := fk.factory(t, true)
		f.Limits.Rounds = 4
		r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
		if err != nil || len(r.Rounds) != 2 || r.Rounds[1].Review == nil || r.Done() != held {
			t.Fatalf("with a reason that holds %v: %+v, %v", held, r, err)
		}
		if !held && !strings.HasPrefix(r.Why, "the reviewer finds again a problem") {
			t.Errorf("the task stops because %q", r.Why)
		}
	}
}

// The reviewer that goes on hears only of the findings its agent heard, under numbers of their own, and what it says
// again is still the one of the whole review.
func TestAFindingSaidAgainIsTheOneOfTheWholeReview(t *testing.T) {
	v := &Review{Summary: "Two problems.", Findings: []Finding{{File: "a.go", Line: 1, Severity: "minor", Problem: "x"}, {File: "b.go", Line: 2, Severity: "major", Problem: "y"}}}
	rounds := []Round{{Number: 1, Review: v}, {Number: 2, Told: "Fix this:\n" + listFindings(v.Findings[1:])}}
	last, _ := replied(rounds, nil)
	if last == nil || len(last.Findings) != 1 {
		t.Fatalf("the reviewer hears of %+v", last)
	}
	again := againOf([]Finding{{File: "c.go", Severity: "major", Problem: "y, moved", Again: 1}, {File: "d.go", Severity: "major", Problem: "z", Again: 2}}, last)
	if again[0].Again != 2 || again[1].Again != 0 {
		t.Errorf("the findings said again are %+v", again)
	}
	rounds[1].Review = &Review{Summary: "Still there.", Findings: again}
	if f, ok := repeated(rounds); !ok || f.File != "c.go" {
		t.Errorf("the finding that comes back is %+v, %v", f, ok)
	}
}

func TestARoundThatChangesNothingAfterTheUserSaidSomethingReachesTheReviewer(t *testing.T) {
	t.Parallel()
	const note = "That finding is not real: leave the line as it is."
	for name, c := range map[string]struct {
		rounds, option int
		note, verdict  string
		done, reviewed bool
	}{
		"a note to another round":                        {rounds: 5, option: 2, note: note, done: true, reviewed: true},
		"a note the reviewer does not agree with":        {rounds: 5, option: 2, note: note, verdict: "major", reviewed: true},
		"another round, and nothing else":                {rounds: 5, option: 2},
		"a note to the round of a task out of rounds":    {rounds: 1, option: 1, note: note, done: true, reviewed: true},
		"the round of a task out of rounds, and no note": {rounds: 1, option: 1},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", firstRoundOnly)
			fk.set(t, "verdict-1", "major")
			if c.verdict != "" {
				fk.set(t, "verdict-2", c.verdict)
			}
			f := roundsOf(t, fk, c.rounds)
			task := Task{Source: source(t), Text: "Add work.txt"}
			r, err := f.Run(context.Background(), task)
			if err != nil || r.Decision == nil {
				t.Fatalf("report = %+v, %v", r, err)
			}
			task.Prior, task.Reply = &r, r.Decision.Chosen(c.option, c.note)
			r2, err := f.Run(context.Background(), task)
			if err != nil {
				t.Fatal(err)
			}
			if last := r2.Last(); len(r2.Rounds) != len(r.Rounds)+1 || r2.Done() != c.done || (last.Review != nil) != c.reviewed {
				t.Fatalf("after the user's choice: %+v", r2)
			}
			if !c.done {
				stuckDecision(t, r2, "", 4)
			}
			if !c.reviewed {
				return
			}
			// The agent's round and its review come after the runs of the task before, which ended with its description.
			before := 2*len(r.Rounds) + 1
			if c.rounds == 5 {
				before--
			}
			if p := fk.get(t, "prompt-"+strconv.Itoa(before+2)); !strings.Contains(p, note) || !strings.Contains(p, "already read this change and found:") {
				t.Errorf("the reviewer was asked:\n%s", p)
			}
		})
	}
}

func TestWhatTheUserSaysToARoundThatChangesNothingReachesTheReviewer(t *testing.T) {
	t.Parallel()
	const say = "The finding is wrong: leave it."
	fk := newFake(t)
	fk.set(t, "implementer", `S="`+fk.state+`"
if [ -f work.txt ]; then touch "$S/second"; while [ ! -f "$S/heard" ]; do sleep 0.05; done; fi
`+firstRoundOnly)
	fk.set(t, "verdict-1", "major")
	said := false
	inbox := func() []string {
		if _, err := os.Stat(filepath.Join(fk.state, "second")); err != nil {
			return nil
		}
		if said {
			// The round ends once kamar has what the user said.
			fk.set(t, "heard", "")
			return nil
		}
		said = true
		return []string{say}
	}
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt", Inbox: inbox})
	if err != nil || !r.Done() || len(r.Rounds) != 2 || r.Rounds[1].Review == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if p := fk.get(t, "prompt-4"); !strings.Contains(p, say) {
		t.Errorf("the reviewer was asked:\n%s", p)
	}
}

func TestARoundThatLeavesItsMapsLackingTheSameGoesToTheUser(t *testing.T) {
	t.Parallel()
	maps := func(evidence, third string) string {
		return `Did it.\n\nEVIDENCE MAP\n` + evidence + `\n\nWORK MAP\n1: work.txt:1\n2: work.txt:1\n` + third + `\n\nREMOVED\n- nothing\n\nVerified: ran it.`
	}
	const shown, third = "1: go-test.txt", "3: work.txt:1"
	noPoint, noProof, neither, whole := maps(shown, ""), maps("", third), maps("", ""), maps(shown, third)
	const changes = `echo more >> work.txt && git add work.txt && git commit --quiet -m more`
	for name, c := range map[string]struct {
		says        []string
		implementer string
		rounds      int
		why         string
	}{
		"the same point":             {says: []string{noPoint, noPoint}, rounds: 2, why: `the work map still lacks points and the last round added none: what to do, point 3, "Say the page count."`},
		"the same proof":             {says: []string{noProof, noProof}, rounds: 2, why: `the evidence map still lacks proofs and the last round added none: point 1, "The pager shows page 2."`},
		"one less, then the same":    {says: []string{neither, noPoint, noPoint}, rounds: 3, why: "the work map still lacks points and the last round added none: "},
		"one less, then none":        {says: []string{neither, noPoint, whole}, rounds: 3},
		"the same, but changes code": {says: []string{noPoint, noPoint, whole}, implementer: changes, rounds: 3},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			implementer := firstRoundOnly
			if c.implementer != "" {
				implementer = c.implementer
			}
			fk.set(t, "implementer", `printf 'ok\n' > "$KAMAR_EVIDENCE/go-test.txt"
`+implementer)
			for i, says := range c.says {
				fk.set(t, "says-"+strconv.Itoa(i+1), says)
			}
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: todoTask})
			if err != nil || len(r.Rounds) != c.rounds || r.Done() != (c.why == "") || !strings.HasPrefix(r.Why, c.why) {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if c.why != "" {
				stuckDecision(t, r, "Missing: ", 4)
			}
		})
	}
}

func TestAnotherRoundForWhatTheMapsLackStopsAgainOrGoesOn(t *testing.T) {
	t.Parallel()
	maps := func(third string) string {
		return `Did it.\n\nEVIDENCE MAP\n1: go-test.txt\n\nWORK MAP\n1: work.txt:1\n2: work.txt:1\n` + third + `\n\nREMOVED\n- nothing\n\nVerified: ran it.`
	}
	fk := newFake(t)
	fk.set(t, "implementer", `printf 'ok\n' > "$KAMAR_EVIDENCE/go-test.txt"
`+firstRoundOnly)
	// The third run writes the pull request's description of the task that stopped, and so does the fifth.
	for _, n := range []string{"1", "2", "4"} {
		fk.set(t, "says-"+n, maps(""))
	}
	fk.set(t, "says-6", maps("3: work.txt:1"))
	f := roundsOf(t, fk, 5)
	task := Task{Source: source(t), Text: todoTask}
	r, err := f.Run(context.Background(), task)
	if err != nil || r.Decision == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	task.Prior, task.Reply = &r, r.Decision.Chosen(2, "")
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.NeedsHuman || len(r2.Rounds) != 3 {
		t.Fatalf("after another round that lacks the same: %+v, %v", r2, err)
	}
	stuckDecision(t, r2, "Missing: what to do, point 3", 4)
	task.Prior, task.Reply = &r2, r2.Decision.Chosen(2, "")
	if r3, err := f.Run(context.Background(), task); err != nil || !r3.Done() || len(r3.Rounds) != 4 {
		t.Errorf("after another round that lacks nothing: %+v, %v", r3, err)
	}
}

func TestAReportWhoseMapLacksTheSameGoesToTheUser(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", "The cache is stale.")
	fk.set(t, "says-2", "The cache is stale, I say again.")
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: doneTask, ReportOnly: true})
	if err != nil || !r.NeedsHuman || len(r.Rounds) != 2 || !strings.HasPrefix(r.Why, "the evidence map still lacks proofs and the last round added none: ") {
		t.Fatalf("report = %+v, %v", r, err)
	}
	stuckDecision(t, r, "Missing: point 1", 3)
}

func TestAPullRequestAfterARoundThatChangedNothingSaysWhatTheJudgedRoundDid(t *testing.T) {
	t.Parallel()
	const left = `The finding is wrong.\nVerified: not run, nothing changed.`
	file := []gates.Gate{{Name: "file", Command: "test -f work.txt"}}
	for name, c := range map[string]struct {
		verdicts []string
		says     map[string]string
		verified string
	}{
		"after the first review": {verdicts: []string{"major"}, says: map[string]string{"1": `Did it.\nVerified: paged to page 2.`, "3": left},
			verified: "## Verified\n\npaged to page 2.\n\n## "},
		"after a round at the minor findings": {verdicts: []string{"minor", "major"},
			says:     map[string]string{"1": `Did it.\nVerified: paged to page 2.`, "3": `Renamed it.\nVerified: ran go test.`, "5": left},
			verified: "## Verified\n\npaged to page 2.\n\nAfter the minor findings of the review: ran go test.\n\n## "},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			for i, v := range c.verdicts {
				fk.set(t, "verdict-"+strconv.Itoa(i+1), v)
			}
			for n, says := range c.says {
				fk.set(t, "says-"+n, says)
			}
			// Every round but the last changes the code.
			fk.set(t, "implementer", `[ "$(cat "`+fk.state+`/count")" = `+strconv.Itoa(2*len(c.verdicts)+1)+` ] || { echo more >> work.txt && git add work.txt && git commit --quiet -m work; }`)
			f := roundsOf(t, fk, 5)
			task := Task{Source: source(t), Text: "Add work.txt", Gates: file}
			r, err := f.Run(context.Background(), task)
			if err != nil || !strings.Contains(r.Why, "the last round changed nothing") || r.Last().Gates != nil {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if body := f.PullRequest(r, task, false).Body; !strings.Contains(body, c.verified) || strings.Contains(body, "not run") ||
				!strings.Contains(body, "## Checks\n\n- file: `test -f work.txt` passed\n") {
				t.Errorf("the pull request says:\n%s", body)
			}
			if body := f.PullRequest(r, task, true).Body; !strings.HasSuffix(body, "## Checks\n\n- file: passed\n") {
				t.Errorf("the public pull request says:\n%s", body)
			}
		})
	}
}

func TestTheAgentDoesNotHearOfWhatTheSecondReadingDidNotConfirm(t *testing.T) {
	t.Parallel()
	const typo, lost = "a typo in the title", "it loses the last line"
	for name, c := range map[string]struct{ open, asked string }{
		"beside a minor finding": {"minor", "approved it, with these minor findings:\n- [minor] work.txt: " + typo},
		"beside one that blocks": {"major", "found these problems:\n- [major] work.txt: " + typo},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "verdict-1", `{"summary":"Two.","findings":[{"file":"work.txt","severity":"blocker","problem":"`+lost+`"},{"file":"work.txt","severity":"`+c.open+`","problem":"`+typo+`"}]}`)
			fk.set(t, "confirm-1", `{"verdicts":[{"finding":1,"stands":false,"why":"work.txt:1 keeps every line"}]}`)
			fk.set(t, "verdict-2", "minor")
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil || !r.Done() || len(r.Rounds) != 3 {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if p := fk.get(t, "prompt-3"); !strings.Contains(p, c.asked) || strings.Contains(p, lost) {
				t.Errorf("the agent was asked:\n%s", p)
			}
			if p := fk.get(t, "prompt-4"); !strings.Contains(p, typo) || !strings.Contains(p, lost) || !strings.Contains(p, "did not confirm it: work.txt:1 keeps every line") {
				t.Errorf("the reviewer was asked:\n%s", p)
			}
			if p := fk.get(t, "prompt-5"); strings.Contains(p, lost) {
				t.Errorf("the agent's next round was asked:\n%s", p)
			}
		})
	}
}

func TestAFindingThatComesBackAfterOtherRoundsGoesToTheUser(t *testing.T) {
	t.Parallel()
	for name, between := range map[string]string{"another finding": newMajor(2), "the round at the minor ones": "minor"} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "verdict-1", "major")
			fk.set(t, "verdict-2", between)
			fk.set(t, "verdict-3", "major")
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil {
				t.Fatal(err)
			}
			if !r.NeedsHuman || len(r.Rounds) != 3 || !strings.HasPrefix(r.Why, "the reviewer finds again a problem") {
				t.Errorf("report = %+v", r)
			}
		})
	}
}

func TestARoundThatChangesOnlyItsMaps(t *testing.T) {
	t.Parallel()
	maps := func(third, removes string) string {
		return `Did it.\n\nEVIDENCE MAP\n1: go-test.txt\n\nWORK MAP\n1: work.txt:1\n2: work.txt:1\n3: ` + third + `\n\nREMOVED\n` + removes + `\n\nVerified: ran it.`
	}
	hides := `{"summary":"It hides a removal.","findings":[{"file":"work.txt","severity":"major","problem":"the list does not name the old pager"}]}`
	other := `{"summary":"Another thing.","findings":[{"file":"work.txt","severity":"major","problem":"it has no title"}]}`
	first := maps("not done: it waits for the next change", "- the old menu: nothing opens it\\n- `less`: the pager does it")
	for name, c := range map[string]struct {
		says, verdict  string
		done, reviewed bool
	}{
		"the same":                        {says: first},
		"the same in other words":         {says: maps("not done: left for a later one", "- Less: it is the pager's now\\n- the `old menu`: nobody uses it")},
		"another line cited":              {says: strings.Replace(first, "2: work.txt:1", "2: work.txt:1-1", 1)},
		"another thing removed":           {says: maps("not done: it waits", "- the old menu: nothing opens it\\n- less: the pager does it\\n- the old pager: the new one replaces it"), done: true, reviewed: true},
		"another point done":              {says: maps("work.txt:1", "- the old menu: nothing opens it\\n- less: the pager does it"), done: true, reviewed: true},
		"another thing, and still blocks": {says: maps("not done: it waits", "- the old pager: the new one replaces it"), verdict: other, reviewed: true},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", `printf 'ok\n' > "$KAMAR_EVIDENCE/go-test.txt"
`+firstRoundOnly)
			fk.set(t, "says-1", first)
			fk.set(t, "says-3", c.says)
			fk.set(t, "verdict-1", hides)
			if c.verdict != "" {
				fk.set(t, "verdict-2", c.verdict)
			}
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: todoTask})
			if err != nil || len(r.Rounds) != 2 || r.Done() != c.done || (r.Rounds[1].Review != nil) != c.reviewed {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if c.done {
				return
			}
			what := "the list does not name the old pager"
			if c.verdict != "" {
				what = "it has no title"
			}
			if want := "the reviewer still finds problems and the last round changed nothing: work.txt " + what; r.Why != want {
				t.Errorf("why = %q, not %q", r.Why, want)
			}
			stuckDecision(t, r, "Its agent said: Did it.", 4)
			if say := r.Decision.Options[1].Say; !strings.Contains(say, what) {
				t.Errorf("another round would be at:\n%s", say)
			}
		})
	}
}

func TestARoundThatChangesOnlyItsShortcuts(t *testing.T) {
	t.Parallel()
	const first = "work.txt is always one line; did not try it with no network"
	for name, c := range map[string]struct {
		before, says   string
		done, reviewed bool
	}{
		"the same":                    {before: first, says: first},
		"the same in other words":     {before: first, says: "work.txt has one line, always; not tried without a network"},
		"one it undid":                {before: first, says: "work.txt is always one line"},
		"none, as before":             {before: "none", says: "none"},
		"one more":                    {before: first, says: first + "; dropped the test of the pager", done: true, reviewed: true},
		"one when it had said none":   {before: "none", says: "dropped the test of the pager", done: true, reviewed: true},
		"none, when it said no words": {says: "none"},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", firstRoundOnly)
			line := ""
			if c.before != "" {
				line = `\nShortcuts: ` + c.before
			}
			fk.set(t, "says-1", `Did it.`+line+`\nVerified: ran it.`)
			fk.set(t, "says-3", `Left it.\nShortcuts: `+c.says+`\nVerified: ran it.`)
			fk.set(t, "verdict-1", `{"summary":"It hides a shortcut.","findings":[{"file":"work.txt","severity":"major","problem":"it does not declare the test it dropped"}]}`)
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil || len(r.Rounds) != 2 || r.Done() != c.done || (r.Rounds[1].Review != nil) != c.reviewed {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if c.done {
				return
			}
			stuckDecision(t, r, "Its agent said: Left it.", 4)
			if got := r.Decision.Context; got != "Its agent said: Left it." {
				t.Errorf("the decision's context = %q", got)
			}
		})
	}
}

func TestWhatBlocksAReportIsReadAgainToo(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", "The cache is stale: cache.go:3.")
	fk.set(t, "verdict-1", `{"summary":"A guess.","findings":[{"file":"report","severity":"blocker","problem":"it cites nothing"}]}`)
	fk.set(t, "confirm-1", `{"verdicts":[{"finding":1,"stands":false,"why":"it cites cache.go:3"}]}`)
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Say why it is slow.", ReportOnly: true})
	if err != nil || !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Review.Findings[0].Was != "blocker" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if p := fk.get(t, "confirm-prompt-1"); !strings.Contains(p, "<report>\nThe cache is stale: cache.go:3.\n</report>") || !strings.Contains(p, "1. [blocker] report: it cites nothing") ||
		strings.Contains(p, "git diff") {
		t.Errorf("the second reading of the report was asked as:\n%s", p)
	}
}

func TestTheSecondReadingOfAReportIsGivenAllThatIsJudgedOfIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		says, problem string
		investigates  bool
		want          []string
	}{
		"an issue it proposes": {`The cache is stale: cache.go:3.\nISSUES FOR LINEAR\n[{\"title\":\"Expire the cache\",\"body\":\"Someday.\",\"team\":\"OPS\"}]`,
			"the issue does not say when it is done", false, []string{"1. Expire the cache (team OPS)\n   Someday.", "changed nothing in it"}},
		"the decision it ends with": {investigationSays, "it recommends silencing an error of the users", true,
			[]string{"What does kamar do with this error?", "1. Silence it (recommended): " + closingEffect(DoSilence, false), "2. Leave it"}},
		"a decision it lacks": {`Verdict: unknown, low confidence, still happening\n\nNo logs.`, "it gives no decision", true, []string{"None: it gave none"}},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", "true")
			fk.set(t, "says-1", c.says)
			fk.set(t, "verdict-1", `{"summary":"No.","findings":[{"file":"report","severity":"blocker","problem":"`+c.problem+`"}]}`)
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Say why it is slow.", Notes: "Issues say when they are done.", ReportOnly: true, Investigates: c.investigates})
			if err != nil || len(r.Rounds) != 2 || !r.Rounds[0].Review.Findings[0].Blocks() {
				t.Fatalf("report = %+v, %v", r, err)
			}
			p := fk.get(t, "confirm-prompt-1")
			for _, want := range append(c.want, "1. [blocker] report: "+c.problem, "Issues say when they are done.", "<report>\n") {
				if !strings.Contains(p, want) {
					t.Errorf("the second reading was not given %q:\n%s", want, p)
				}
			}
		})
	}
}

func TestTheSecondReadingOfAChangeIsGivenAllThatIsJudgedOfIt(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", `printf 'ok\n' > "$KAMAR_EVIDENCE/go-test.txt"
echo one >> work.txt && git add work.txt && git commit --quiet -m work`)
	fk.set(t, "says-1", `Did it.\n\nShortcuts: dropped the test of the pager\n\nEVIDENCE MAP\n1: go-test.txt\n\nWORK MAP\n1: work.txt:1\n2: work.txt:1\n3: not done: it waits\n\nREMOVED\n- the old menu: nothing opens it\n\nVerified: opened the pager.`)
	fk.set(t, "verdict-1", `{"summary":"It hides a removal.","findings":[{"file":"work.txt","severity":"blocker","problem":"the list does not name the old pager"}]}`)
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: todoTask, Notes: "Say what goes away."})
	if err != nil || len(r.Rounds) < 1 || r.Rounds[0].Review == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	p := fk.get(t, "confirm-prompt-1")
	for _, want := range []string{"dropped the test of the pager", "not done: it waits", "- the old menu: nothing opens it", "go-test.txt", "opened the pager", "Say what goes away.",
		"1. [blocker] work.txt: the list does not name the old pager"} {
		if !strings.Contains(p, want) {
			t.Errorf("the second reading was not given %q:\n%s", want, p)
		}
	}
	// It is what the reviewer was given, word for word.
	_, given, _ := strings.Cut(p, "<given>\n")
	if given, _, _ = strings.Cut(given, "\n</given>"); given == "" || !strings.Contains(fk.get(t, "prompt-2"), given) {
		t.Errorf("the second reading was given what the reviewer was not:\n%s", given)
	}
}

func TestAFindingThatComesBackOnAReportGoesToTheUser(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "verdict-1", `{"summary":"A guess.","findings":[{"file":"report","severity":"major","problem":"it cites nothing"}]}`)
	fk.set(t, "verdict-2", `{"summary":"Still.","findings":[{"file":"report","severity":"major","problem":"no source for the cache","again":1}]}`)
	r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Say why it is slow.", ReportOnly: true})
	if err != nil || !r.NeedsHuman || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// A report has no pull request to open.
	stuckDecision(t, r, "Found again: report no source for the cache", 3)
	if p := fk.get(t, "prompt-4"); !strings.Contains(p, "already read an earlier version of this report and found:\n1. [major] report: it cites nothing") {
		t.Errorf("the second reviewer of the report was asked:\n%s", p)
	}
}
