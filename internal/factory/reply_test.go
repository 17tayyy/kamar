package factory

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
)

// leavesFrom is a fake implementer that commits a change but in the n-th call, in which it leaves what it was told.
func leavesFrom(fk fake, n string) string {
	return "S=\"" + fk.state + "\"\n" + `if [ "$(cat "$S/count")" != ` + n + ` ]; then echo change >> work.txt && git add work.txt && git commit --quiet -m work; fi`
}

func TestTheNextReviewerReadsWhyTheAgentLeftAFinding(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", leavesFrom(fk, "3"))
	fk.set(t, "verdict-1", "major")
	fk.set(t, "says-3", `Changed nothing.\n- work.txt:1: left, since the task asks for that line.\nShortcuts: skipped the slow test.\nVerified: ran cat work.txt.`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	review := fk.get(t, "prompt-4")
	if want := "1. [major] work.txt:1: the major problem Fix: do it right\n\nWhat the agent replied:\n<reply>\nChanged nothing.\n" +
		"- work.txt:1: left, since the task asks for that line.\n</reply>\n\nThe agent then worked on it."; !strings.Contains(review, want) {
		t.Errorf("the next reviewer does not read the reason beside the finding:\n%s", review)
	}
	for _, want := range []string{"When it holds, the finding is closed", "say in its problem why the reason does not hold"} {
		if !strings.Contains(review, want) {
			t.Errorf("the next reviewer is not told %q:\n%s", want, review)
		}
	}
	for _, once := range []string{"skipped the slow test.", "ran cat work.txt."} {
		if strings.Count(review, once) != 1 {
			t.Errorf("the next reviewer reads %q %d times:\n%s", once, strings.Count(review, once), review)
		}
	}
	if first := fk.get(t, "prompt-2"); strings.Contains(first, "What the agent replied") {
		t.Errorf("the first reviewer, with no findings before it, reads a reply:\n%s", first)
	}
}

func TestTheReviewerAfterTheMinorRoundReadsWhyTheAgentLeftAFinding(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", leavesFrom(fk, "3"))
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-3", `Changed nothing.\nNot fixed: work.txt:1, the minor problem, since the task wants it so.\nVerified: nothing to run.`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || len(r.Rounds) != 2 || !r.Rounds[1].Minors {
		t.Fatalf("report = %+v, %v", r, err)
	}
	review := fk.get(t, "prompt-4")
	if want := "1. [minor] work.txt:1: the minor problem Fix: do it right\n\nWhat the agent replied:\n<reply>\nChanged nothing.\n" +
		"Not fixed: work.txt:1, the minor problem, since the task wants it so.\n</reply>\n"; !strings.Contains(review, want) {
		t.Errorf("the reviewer after the minor round does not read the reason beside the finding:\n%s", review)
	}
	if !strings.Contains(review, "When it holds, the finding is closed") {
		t.Errorf("the reviewer after the minor round is not told to judge the reason:\n%s", review)
	}
}

// The round that answers the findings may break the checks: the reviewer reads the change only after the round that
// fixes them, which need not say the reason again.
func TestTheReasonReachesTheReviewerPastARoundThatFixesTheChecks(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "says-1", "The very first summary.")
	fk.set(t, "says-3", `- work.txt:1: left, since the task asks for that line.\nVerified: not run.`)
	fk.set(t, "says-4", `Added the line the check wants.\nVerified: ran the check.`)
	f := fk.factory(t, true)
	f.Limits.Rounds = 3
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "not-two", Command: "test $(wc -l < work.txt) -ne 2 || { echo two lines; exit 1; }"}}})
	if err != nil || !r.Done() || len(r.Rounds) != 3 || r.Rounds[1].Review != nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	review := fk.get(t, "prompt-5")
	if want := "<reply>\n- work.txt:1: left, since the task asks for that line.\n\nAdded the line the check wants.\n</reply>"; !strings.Contains(review, want) {
		t.Errorf("the reviewer lacks what the agent said in both rounds:\n%s", review)
	}
	if strings.Contains(review, "The very first summary.") {
		t.Errorf("the reviewer reads as a reply what the agent said before the findings:\n%s", review)
	}
}

func TestWithoutAReplyTheNextReviewerIsAskedAsBefore(t *testing.T) {
	t.Parallel()
	for name, says := range map[string]string{"nothing": "", "only lines of their own": `Shortcuts: none\nVerified: ran it.`} {
		fk := newFake(t)
		fk.set(t, "verdict-1", "major")
		fk.set(t, "says-3", says)
		r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
		if err != nil || !r.Done() || len(r.Rounds) != 2 {
			t.Fatalf("%s: report = %+v, %v", name, r, err)
		}
		at := git(t, r.Worktree.Dir, "rev-parse", "HEAD~1")
		want := "The task it was given:\nAdd work.txt\n\nYou, or another reviewer, already read this change and found:\n" +
			"1. [major] work.txt:1: the major problem Fix: do it right\n\nThe agent then worked on it. Read what it changed since: git diff " + at +
			"..HEAD, and git log " + at + "..HEAD. Check whether those findings are fixed, and look for problems the fix brings. " +
			"Do not repeat a finding that is fixed. Before you approve, review the whole change again, git diff origin/main...HEAD, not just the fix: " +
			"a problem anywhere in it counts.\n" +
			"For one of those above that is still not fixed, wherever it is now, give its number as again. Do not repeat one a second " +
			"reading did not confirm unless you can show what that reading missed.\n\nJudge the change against the task:\n"
		if review := fk.get(t, "prompt-4"); !strings.Contains(review, want) {
			t.Errorf("%s: the next reviewer was asked as:\n%s", name, review)
		}
	}
}

func TestTheAgentNamesEachFindingItLeaves(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "verdict-2", "major")
	if _, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"}); err != nil {
		t.Fatal(err)
	}
	for prompt, want := range map[string]string{
		"prompt-3": `a line that starts with "Not fixed:", in these words whatever language you write in, and says the finding, by its file:line`,
		"prompt-5": "for each point you left, a line that names it, a finding by its file:line as given above, and says why you left it",
	} {
		if got := fk.get(t, prompt); !strings.Contains(got, want) {
			t.Errorf("%s does not ask %q:\n%s", prompt, want, got)
		}
	}
}

// A task out of rounds that the user has go on starts another run: its reviewer reads the whole change again, and why
// the agent left what the review before the stop found.
func TestAfterAnotherRoundTheReviewerReadsWhyTheAgentLeftAFinding(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", leavesFrom(fk, "6"))
	fk.set(t, "verdict-1", "major")
	fk.set(t, "verdict-2", "major")
	fk.set(t, "says-3", "What it said before the last review.")
	fk.set(t, "says-6", `Changed nothing.\n- work.txt:1: left, since the task asks for that line.\nVerified: ran cat work.txt.`)
	f := fk.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.NeedsHuman || r.Decision == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	task.Prior, task.Reply = &r, r.Decision.Chosen(1, "")
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() || len(r2.Rounds) != 3 {
		t.Fatalf("after another round: %+v, %v", r2, err)
	}
	if asked := fk.get(t, "prompt-6"); !strings.Contains(asked, "for each finding of a reviewer you were given and left, a line that names it by its file:line as given, and says why you left it") {
		t.Errorf("the agent that goes on is not asked to name what it leaves:\n%s", asked)
	}
	review := fk.get(t, "prompt-7")
	if want := "already read this change and found:\n1. [major] work.txt:1: the major problem Fix: do it right\n\nWhat the agent replied:\n<reply>\nChanged nothing.\n" +
		"- work.txt:1: left, since the task asks for that line.\n</reply>\n\nThe task then went on, and the agent worked on it again. " +
		"Read the whole change with git diff origin/main...HEAD"; !strings.Contains(review, want) {
		t.Errorf("the reviewer does not read the reason beside the finding:\n%s", review)
	}
	for _, want := range []string{"When it holds, the finding is closed", "That the user passed a finding on to the agent does not make its reason wrong"} {
		if !strings.Contains(review, want) {
			t.Errorf("the reviewer is not told %q:\n%s", want, review)
		}
	}
	if strings.Contains(review, "..HEAD. Check") || strings.Contains(review, "What it said before the last review.") {
		t.Errorf("the reviewer reads only a part of the change, or an older reply:\n%s", review)
	}
}

func TestATaskThatGoesOnWithNoFindingsOrNoReplyIsReviewedAsBefore(t *testing.T) {
	t.Parallel()
	want := "The task it was given:\nAdd work.txt\n\nRead what it changed with git diff origin/main...HEAD and git log origin/main..HEAD, " +
		"and read the code around it as you need.\n\nJudge the change against the task:\n"
	for name, c := range map[string]struct {
		verdicts   []string
		says, run  string
		review     string
		needsHuman bool
	}{
		"approved with no findings": {says: "Added a line.", run: "4", review: "prompt-5"},
		"no reply":                  {verdicts: []string{"major", "major"}, says: "Verified: ran it.", run: "6", review: "prompt-7", needsHuman: true},
	} {
		fk := newFake(t)
		for i, v := range c.verdicts {
			fk.set(t, "verdict-"+strconv.Itoa(i+1), v)
		}
		fk.set(t, "says-"+c.run, c.says)
		f := fk.factory(t, true)
		task := Task{Source: source(t), Text: "Add work.txt"}
		r, err := f.Run(context.Background(), task)
		if err != nil || r.NeedsHuman != c.needsHuman {
			t.Fatalf("%s: report = %+v, %v", name, r, err)
		}
		task.Prior, task.Reply = &r, "Go on."
		if r.Decision != nil {
			task.Reply = r.Decision.Chosen(1, "")
		}
		if r, err = f.Run(context.Background(), task); err != nil || !r.Done() {
			t.Fatalf("%s: after going on: %+v, %v", name, r, err)
		}
		if review := fk.get(t, c.review); !strings.Contains(review, want) {
			t.Errorf("%s: the reviewer was asked as:\n%s", name, review)
		}
	}
}

func TestAReviewThatDidNotFinishIsNotTheLastOne(t *testing.T) {
	found := &Review{Summary: "One problem.", Findings: []Finding{{File: "a.go", Line: 1, Severity: "major", Problem: "x"}}}
	says := func(text string, v *Review) Round { return Round{Agent: agent.Result{Text: text}, Review: v} }
	last, reply := replied([]Round{says("Did it.", found), says("a.go:1: left, since y.", &Review{}), says("Went on.\nVerified: ran it.", nil)}, nil)
	if last != found || reply != "a.go:1: left, since y.\n\nWent on." {
		t.Errorf("the last review = %+v, the reply = %q", last, reply)
	}
	last, reply = replied([]Round{says("Did it.", found), says("Fixed it.", &Review{Summary: "Looks right."}), says("Added z.", nil)}, nil)
	if last != nil || reply != "" {
		t.Errorf("after an approval, the last review = %+v, the reply = %q", last, reply)
	}
	last, reply = replied([]Round{says("Did it.", found), says("Read it.", nil)}, &NewAgent{After: 1, Has: keptPublished})
	if last != nil || reply != "" {
		t.Errorf("for a new agent that was told nothing, the last review = %+v, the reply = %q", last, reply)
	}
}

// The findings of a review are not what the agent replies to when it never heard of them, nor when it started without
// the work they are about.
func TestTheReviewerHearsOfFindingsOnlyWhenTheAgentDid(t *testing.T) {
	t.Parallel()
	const words = "Also mind the tests."
	for _, c := range []struct {
		name                       string
		moved, published, passedOn bool
		reads                      bool
	}{
		{name: "the user says something else", reads: false},
		{name: "the user passes them on", passedOn: true, reads: true},
		{name: "moved, with nothing published", moved: true, passedOn: true, reads: false},
		{name: "moved, with its branch published", moved: true, published: true, passedOn: true, reads: true},
		{name: "moved, with its branch published, and the user says something else", moved: true, published: true, reads: false},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := source(t)
			fk := newFake(t)
			fk.set(t, "verdict-1", "major")
			fk.set(t, "verdict-2", "major")
			fk.set(t, "says-6", "Went on with it.")
			f := fk.factory(t, true)
			task := Task{Source: src, Text: "Add work.txt", Machine: "desk"}
			r, err := f.Run(context.Background(), task)
			if err != nil || !r.NeedsHuman || r.Decision == nil {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if c.published {
				git(t, r.Worktree.Dir, "push", "--quiet", src, "HEAD:refs/heads/"+r.Worktree.Branch)
			}
			task.ID, task.Prior, task.Reply = r.ID, &r, words
			if c.passedOn {
				task.Reply = r.Decision.Chosen(1, words)
			}
			if c.moved {
				f.Data, task.Machine, task.Moved = t.TempDir(), "laptop", true
			}
			r2, err := f.Run(context.Background(), task)
			if err != nil || !r2.Done() || len(r2.Rounds) != 3 {
				t.Fatalf("after going on: %+v, %v", r2, err)
			}
			review := fk.get(t, "prompt-7")
			if !strings.Contains(review, words) || !strings.Contains(review, "Read ") || !strings.Contains(review, "git diff origin/main...HEAD") {
				t.Errorf("the reviewer does not read the whole change:\n%s", review)
			}
			if got := strings.Contains(review, "already read this change"); got != c.reads {
				t.Errorf("the reviewer hears of the review before: %v, not %v:\n%s", got, c.reads, review)
			}
			if got := strings.Contains(review, "What the agent replied:\n<reply>\nWent on with it.\n</reply>"); got != c.reads {
				t.Errorf("the reviewer reads the agent's reply: %v, not %v:\n%s", got, c.reads, review)
			}
		})
	}
}

// A task that ended with a minor finding still open goes on with something else: kamar tells its agent of that finding
// again, so the reviewer reads why it is still there, but not of one the agent never got.
func TestAfterGoingOnTheReviewerReadsWhyAMinorFindingIsStillOpen(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", leavesFrom(fk, "3"))
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-3", `Changed nothing.\nNot fixed: work.txt:1, the minor problem, since the task wants it so.\nVerified: nothing to run.`)
	fk.set(t, "verdict-2", `{"summary":"Two problems.","findings":[{"file":"work.txt","line":1,"severity":"minor","problem":"the same, said otherwise"},`+
		`{"file":"other.txt","line":3,"severity":"minor","problem":"a new one"}]}`)
	fk.set(t, "says-6", `Added a line.\nNot fixed: work.txt:1, the minor problem, since the task wants it so.\nVerified: ran cat work.txt.`)
	f := fk.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Rounds) != 2 || len(r.Last().Review.Findings) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	task.Prior, task.Reply = &r, "Also add a second line."
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() || len(r2.Rounds) != 3 {
		t.Fatalf("after going on: %+v, %v", r2, err)
	}
	if asked := fk.get(t, "prompt-6"); !strings.Contains(asked, "came back to you before") || strings.Contains(asked, "other.txt") {
		t.Errorf("the agent that goes on was asked as:\n%s", asked)
	}
	review := fk.get(t, "prompt-7")
	if want := "already read this change and found:\n1. [minor] work.txt:1: the same, said otherwise\n\nWhat the agent replied:\n<reply>\nAdded a line.\n" +
		"Not fixed: work.txt:1, the minor problem, since the task wants it so.\n</reply>\n\nThe task then went on"; !strings.Contains(review, want) {
		t.Errorf("the reviewer does not read the reason beside the finding:\n%s", review)
	}
	if strings.Contains(review, "other.txt") {
		t.Errorf("the reviewer is told of a finding the agent never got as if it had replied to it:\n%s", review)
	}
}

// A task with its branch published moves to another computer while its agent worked on the findings: the new agent has
// neither that round nor its findings, but for the minor ones, which kamar tells it again.
func TestATaskMovedWhileItsAgentFixedTheFindingsIsReviewedByWhatTheNewAgentHeard(t *testing.T) {
	t.Parallel()
	for verdict, reads := range map[string]bool{"major": false, "minor": true} {
		src := source(t)
		fk := newFake(t)
		fk.set(t, "verdict-1", verdict)
		fk.set(t, "says-3", "What the agent before said.")
		fk.set(t, "says-6", "Went on with it.")
		f := fk.factory(t, true)
		task := Task{Source: src, Text: "Add work.txt", Machine: "desk"}
		r, err := f.Run(context.Background(), task)
		if err != nil || !r.Done() || len(r.Rounds) != 2 || r.Rounds[1].Told != "" {
			t.Fatalf("%s: report = %+v, %v", verdict, r, err)
		}
		git(t, r.Worktree.Dir, "push", "--quiet", src, "HEAD~1:refs/heads/"+r.Worktree.Branch)
		// The round at the findings was cut before its review, with nothing of it published.
		r.Rounds[1].Cut, r.Rounds[1].Review = true, nil

		f.Data = t.TempDir()
		task.ID, task.Machine, task.Moved, task.Prior, task.Reply = r.ID, "laptop", true, &r, MovedOn+"."
		r2, err := f.Run(context.Background(), task)
		if err != nil || !r2.Done() || len(r2.Rounds) != 3 || r2.NewAgent == nil || r2.NewAgent.Has != keptPublished {
			t.Fatalf("%s: on the new computer: %+v, %v", verdict, r2, err)
		}
		review := fk.get(t, "prompt-7")
		if got := strings.Contains(review, "already read this change"); got != reads {
			t.Errorf("%s: the reviewer hears of the review before: %v, not %v:\n%s", verdict, got, reads, review)
		}
		if got := strings.Contains(review, "<reply>\nWent on with it.\n</reply>"); got != reads {
			t.Errorf("%s: the reviewer reads the new agent's reply alone: %v, not %v:\n%s", verdict, got, reads, review)
		}
	}
}

// The user passed the findings on, but the agent that got them asked something and the task moved with its answer: the
// new agent is told all the user said, the findings too, so the reviewer reads why it leaves one.
func TestTheReviewerReadsWhyANewAgentLeftAFindingTheUserPassedOnBefore(t *testing.T) {
	t.Parallel()
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "verdict-2", "major")
	fk.set(t, "says-6", `What the agent before said.\nQUESTION FOR THE USER\nKeep the line?`)
	fk.set(t, "says-7", `Kept it.\n- work.txt:1: left, since the task asks for that line.\nVerified: ran cat work.txt.`)
	f := fk.factory(t, true)
	task := Task{Source: src, Text: "Add work.txt", Machine: "desk"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.NeedsHuman || r.Decision == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	task.ID, task.Prior, task.Reply = r.ID, &r, r.Decision.Chosen(1, "")
	asked, err := f.Run(context.Background(), task)
	if err != nil || asked.Question != "Keep the line?" || len(asked.Rounds) != 3 {
		t.Fatalf("after another round: %+v, %v", asked, err)
	}
	git(t, asked.Worktree.Dir, "push", "--quiet", src, "HEAD:refs/heads/"+asked.Worktree.Branch)

	f.Data = t.TempDir()
	task.Machine, task.Moved, task.Prior, task.Reply = "laptop", true, &asked, "Yes."
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() || len(r2.Rounds) != 4 || r2.NewAgent == nil || r2.NewAgent.Has != keptPublished {
		t.Fatalf("on the new computer: %+v, %v", r2, err)
	}
	if told := fk.get(t, "prompt-7"); !strings.Contains(told, "[major] work.txt:1: the major problem") {
		t.Fatalf("the new agent is not told the finding:\n%s", told)
	}
	review := fk.get(t, "prompt-8")
	if want := "already read this change and found:\n1. [major] work.txt:1: the major problem Fix: do it right\n\nWhat the agent replied:\n<reply>\nKept it.\n" +
		"- work.txt:1: left, since the task asks for that line.\n</reply>"; !strings.Contains(review, want) {
		t.Errorf("the reviewer does not read the reason beside the finding:\n%s", review)
	}
}

func TestAFindingWithNoLineIsHeardOnlyWhenItSaysTheSame(t *testing.T) {
	on := func(line int, problem string) Finding {
		return Finding{File: "evidence", Line: line, Severity: "minor", Problem: problem}
	}
	for _, c := range []struct {
		name       string
		sent, open Finding
		heard      bool
	}{
		{"another one of the same file, with no line", on(0, "it lacks a log"), on(0, "it lacks the second state"), false},
		{"the same one, with no line", on(0, "it lacks a log"), on(0, "it lacks a log"), true},
		{"the same line, said otherwise", on(3, "it lacks a log"), on(3, "there is no log"), true},
		{"another line", on(3, "it lacks a log"), on(4, "it lacks a log"), false},
	} {
		last, reply := replied([]Round{
			{Review: &Review{Summary: "Right.", Findings: []Finding{c.sent}}},
			{Minors: true, Review: &Review{Summary: "Right.", Findings: []Finding{c.open}}},
			{Told: "Also add z.", Agent: agent.Result{Text: "Added z."}},
		}, nil)
		if got := last != nil && reply != ""; got != c.heard {
			t.Errorf("%s: heard %v, not %v", c.name, got, c.heard)
		}
	}
}
