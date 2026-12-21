package factory

import (
	"context"
	"os"
	"path/filepath"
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
	if body := prBody(r, Task{Text: "Add work.txt"}, "", "", nil); !strings.Contains(body, "Found as blocker; a second reading of the code did not confirm it: work.txt:1 keeps every line") {
		t.Errorf("the pull request does not say why it is minor:\n%s", body)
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
	for name, second := range map[string]string{
		"in the same words":       "major",
		"marked as found already": `{"summary":"Still.","findings":[{"file":"work.txt","line":7,"severity":"major","problem":"said otherwise","again":true}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "verdict-1", "major")
			fk.set(t, "verdict-2", second)
			r, err := roundsOf(t, fk, 5).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil {
				t.Fatal(err)
			}
			if !r.NeedsHuman || len(r.Rounds) != 2 || !strings.HasPrefix(r.Why, "the reviewer finds again a problem the agent had a round to fix: work.txt:") {
				t.Fatalf("report = %+v", r)
			}
			stuckDecision(t, r, "Found again: work.txt:", 4)
		})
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
