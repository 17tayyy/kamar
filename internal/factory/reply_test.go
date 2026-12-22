package factory

import (
	"context"
	"strings"
	"testing"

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
	if want := "- [major] work.txt:1: the major problem Fix: do it right\n\nWhat the agent replied:\n<reply>\nChanged nothing.\n" +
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
	if want := "- [minor] work.txt:1: the minor problem Fix: do it right\n\nWhat the agent replied:\n<reply>\nChanged nothing.\n" +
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
			"- [major] work.txt:1: the major problem Fix: do it right\n\nThe agent then worked on it. Read what it changed since: git diff " + at +
			"..HEAD, and git log " + at + "..HEAD. Check whether those findings are fixed, and look for problems the fix brings. " +
			"Do not repeat a finding that is fixed, and do not raise new points about code the fix did not touch.\n\nJudge the change against the task:\n"
		if review := fk.get(t, "prompt-4"); !strings.Contains(review, want) {
			t.Errorf("%s: the next reviewer was asked as:\n%s", name, review)
		}
	}
}

func TestTheAgentNamesEachFindingItLeaves(t *testing.T) {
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
