package factory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

// trialImplementer is a fake implementer that commits a change when it implements and leaves a log when it tries
// the change end to end, and counts its trials in the file trials.
const trialImplementer = `n=$(cat "$S/count")
if grep -q "Now try it end to end" "$S/prompt-$n"; then
	echo "$n" >> "$S/trials"
	printf '# Log\nPaged.\n' > "$KAMAR_EVIDENCE/log.md"
else
	echo change >> work.txt && git add work.txt && git commit --quiet -m work
fi
`

// trialMaps is what the fake agent says when it tries the change: both maps of todoTask, over the round's log.
const trialMaps = `Tried it.\n\nEVIDENCE MAP\n1: log.md\n\nWORK MAP\n1: work.txt:1\n2: work.txt:1\n3: work.txt:1\n\nREMOVED\n- nothing\n\nVerified: paged to page 2.`

func trialsOf(t *testing.T, fk fake) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fk.state, "trials"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(string(data)), " ")
}

func TestTheRoundAtTheMinorFindingsIsNotTriedAgain(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "S=\""+fk.state+"\"\n"+trialImplementer)
	fk.set(t, "says-1", `Fixed it.\nVerified: not run, the trial comes.`)
	fk.set(t, "says-2", trialMaps)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-4", `Renamed it.\nVerified: ran go test.`)
	f := fk.factory(t, true)
	task := Task{Source: source(t), Text: todoTask, Verify: "open the pager", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if got := trialsOf(t, fk); got != "2" {
		t.Errorf("the change was tried in runs %s, not only in the round the reviewer approved", got)
	}
	approved, minors := r.Rounds[0], r.Rounds[1]
	if !approved.Tried || len(approved.Evidence) != 1 || approved.Verified != "paged to page 2." || len(approved.Proofs) != 1 || len(approved.Work) != 3 {
		t.Errorf("the approved round = %+v", approved)
	}
	if !minors.Minors || minors.Tried || minors.Trial != nil || minors.Unproven != nil || minors.Undone != nil ||
		minors.Proofs != nil || minors.Work != nil || minors.Review == nil || !minors.Review.Approved() {
		t.Errorf("the round at the minor findings = %+v", minors)
	}
	minor := fk.get(t, "prompt-4")
	if !strings.Contains(minor, "approved it, with these minor findings") || !strings.Contains(minor, "do not try it end to end again") ||
		strings.Contains(minor, "EVIDENCE MAP") || strings.Contains(minor, "WORK MAP") {
		t.Errorf("the round at the minor findings was asked as:\n%s", minor)
	}
	review := fk.get(t, "prompt-5")
	if !strings.Contains(review, "already read this change") || !strings.Contains(review, "tried the change as approved this way, and that trial stands for what changed since: paged to page 2.") ||
		!strings.Contains(review, "Of what it changed since, the agent says: ran go test.") {
		t.Errorf("the review after the minor findings was asked as:\n%s", review)
	}
	// The round, its trial, its review, the round at the minor findings, its review, and the pull request's description.
	if n := strings.TrimSpace(fk.get(t, "count")); n != "6" {
		t.Errorf("%s runs", n)
	}
	if v, m := r.Verified(); v != "paged to page 2." || m != "ran go test." {
		t.Errorf("verified = %q, %q", v, m)
	}
	body := f.PullRequest(r, task, false).Body
	if !strings.Contains(body, "## Verified\n\npaged to page 2.\n\nAfter the minor findings of the review: ran go test.\n") {
		t.Errorf("the body does not say how the approved change was tried:\n%s", body)
	}
}

func TestTheRoundAfterAMinorRoundTheReviewerRejectsIsTried(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", "S=\""+fk.state+"\"\n"+trialImplementer)
	fk.set(t, "says-2", trialMaps)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "verdict-2", "major")
	fk.set(t, "says-7", trialMaps)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: todoTask, Verify: "open the pager"})
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 3 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if got := trialsOf(t, fk); got != "2 7" {
		t.Errorf("the change was tried in runs %s", got)
	}
	if rd := r.Rounds[1]; !rd.Minors || rd.Tried || rd.Review == nil || rd.Review.Approved() {
		t.Errorf("the round at the minor findings = %+v", rd)
	}
	if rd := r.Rounds[2]; rd.Minors || !rd.Tried || len(rd.Proofs) != 1 || rd.Unproven != nil || rd.Review == nil || !rd.Review.Approved() {
		t.Errorf("the round after it = %+v", rd)
	}
	if v, m := r.Verified(); v != "paged to page 2." || m != "" {
		t.Errorf("verified = %q, %q", v, m)
	}
}

func TestTheRoundAfterAMinorRoundThatBrokeTheGatesIsTried(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", "S=\""+fk.state+"\"\n"+trialImplementer)
	fk.set(t, "says-2", trialMaps)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-6", trialMaps)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: todoTask, Verify: "open the pager",
		Gates: []gates.Gate{{Name: "not-two", Command: "test $(wc -l < work.txt) -ne 2 || { echo two lines; exit 1; }"}}})
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 3 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if got := trialsOf(t, fk); got != "2 6" {
		t.Errorf("the change was tried in runs %s", got)
	}
	if rd := r.Rounds[1]; !rd.Minors || rd.Tried || gates.Passed(rd.Gates) || rd.Review != nil {
		t.Errorf("the round at the minor findings = %+v", rd)
	}
	if rd := r.Rounds[2]; !rd.Tried || rd.Review == nil || !rd.Review.Approved() {
		t.Errorf("the round after it = %+v", rd)
	}
}

func TestMinorFindingsGoBackUntilTheReviewerFindsNone(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "says-1", `Did it.\nVerified: ran it first.`)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-3", `Fixed the name.\n- **Not fixed:** the minor problem, since the task wants it so.\nVerified: checked the name.`)
	// The reviewer of the round at the minor findings finds one still.
	fk.set(t, "verdict-2", "minor")
	fk.set(t, "says-5", `Fixed it after all.\nVerified: checked again.`)
	f := fk.factory(t, true)
	f.Limits.Rounds = 1
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 3 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if r.Rounds[0].Minors || !r.Rounds[1].Minors || !r.Rounds[2].Minors || r.Rounds[2].Number != 3 {
		t.Errorf("the rounds at the minor findings = %v, %v, %v", r.Rounds[0].Minors, r.Rounds[1].Minors, r.Rounds[2].Minors)
	}
	if v := r.Last().Review; v == nil || !v.Approved() || len(v.Findings) != 0 {
		t.Errorf("the task ended with the review %+v", v)
	}
	again := fk.get(t, "prompt-5")
	if !strings.Contains(again, "approved it, with these minor findings") || !strings.Contains(again, "[minor] work.txt:1: the minor problem Fix: do it right") ||
		!strings.Contains(again, "came back to you before") || !strings.Contains(again, `"Not fixed:"`) {
		t.Errorf("the second round at the minor findings was asked as:\n%s", again)
	}
	if review := fk.get(t, "prompt-6"); !strings.Contains(review, "that trial stands for what changed since: ran it first.") ||
		!strings.Contains(review, "Of what it changed since, the agent says: checked again.") {
		t.Errorf("the review of the second round at the minor findings was asked as:\n%s", review)
	}
	// Three rounds with their reviews, and the pull request's title and description.
	if n := strings.TrimSpace(fk.get(t, "count")); n != "7" {
		t.Errorf("%s runs", n)
	}
	if v, m := r.Verified(); v != "ran it first." || m != "checked the name.\nchecked again." {
		t.Errorf("verified = %q, %q", v, m)
	}
	body := f.PullRequest(r, task, false).Body
	if strings.Contains(body, "Still open") || strings.Contains(body, "chose not to fix") || !strings.Contains(body, "## Review\n\nLooks right.\n\nNo findings.\n") {
		t.Errorf("the body of a change with no finding left:\n%s", body)
	}
}

func TestMinorFindingsGoBackAtMostMinorRoundsTimesAndStayInSight(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	for i := 1; i <= MinorRounds+1; i++ {
		fk.set(t, fmt.Sprintf("verdict-%d", i), "minor")
	}
	f := fk.factory(t, true)
	f.Limits.Rounds = 1
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 1+MinorRounds {
		t.Fatalf("report = %+v, %v", r, err)
	}
	for i, rd := range r.Rounds[1:] {
		if !rd.Minors {
			t.Errorf("round %d is not at the minor findings", i+2)
		}
	}
	if v := r.Last().Review; v == nil || !v.Approved() || len(v.Findings) != 1 {
		t.Errorf("the task ended with the review %+v", v)
	}
	// Each round with its review, and the pull request's title and description: no round after the top.
	if n, want := strings.TrimSpace(fk.get(t, "count")), fmt.Sprint(2*(1+MinorRounds)+1); n != want {
		t.Errorf("%s runs, not %s", n, want)
	}
	body := f.PullRequest(r, task, false).Body
	if want := fmt.Sprintf("## Review\n\nOne problem.\n\nStill open after %d rounds at the minor findings: the reviewer approved the change with these.\n\n"+
		"- [minor] work.txt:1: the minor problem Fix: do it right\n", MinorRounds); !strings.Contains(body, want) {
		t.Errorf("the body does not say what is still open:\n%s", body)
	}
	f.Language = func() string { return "es" }
	if body := f.PullRequest(r, task, false).Body; !strings.Contains(body, fmt.Sprintf("Siguen abiertos tras %d rondas con los hallazgos menores", MinorRounds)) {
		t.Errorf("the body in Spanish does not say what is still open:\n%s", body)
	}

	// Going on, as with the user's word, the minor findings go back again: the top is per run.
	fk.set(t, fmt.Sprintf("verdict-%d", MinorRounds+2), "minor")
	task.Prior, task.Reply = &r, "Also add a second line."
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() || len(r2.Rounds) != 3+MinorRounds {
		t.Fatalf("after going on: %+v, %v", r2, err)
	}
	if goOn, minor := r2.Rounds[1+MinorRounds], r2.Last(); goOn.Minors || goOn.Told == "" || !minor.Minors || minor.Review == nil || len(minor.Review.Findings) != 0 {
		t.Errorf("after going on, the rounds = %+v and %+v", goOn, minor)
	}
	if body := f.PullRequest(r2, task, false).Body; strings.Contains(body, "Siguen abiertos") {
		t.Errorf("the body says findings are open once none is:\n%s", body)
	}
}

func TestARoundAtTheMinorFindingsThatChangesNothingIsTheLast(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	// The agent commits a change but in its round at the minor findings, the third call.
	fk.set(t, "implementer", "S=\""+fk.state+"\"\n"+`if [ "$(cat "$S/count")" != 3 ]; then echo change >> work.txt && git add work.txt && git commit --quiet -m work; fi`)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-3", `Left it.\nNot fixed: the minor problem, since the task wants it so.\nVerified: nothing to run.`)
	fk.set(t, "verdict-2", "minor")
	f := fk.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Rounds) != 2 || !r.Rounds[1].Minors || len(r.Rounds[1].Changes) != 0 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// The round, its review, the round at the minor findings, its review, and the pull request's title and description.
	if n := strings.TrimSpace(fk.get(t, "count")); n != "5" {
		t.Errorf("%s runs", n)
	}
	body := f.PullRequest(r, task, false).Body
	if !strings.Contains(body, "## What the agent chose not to fix\n\n- the minor problem, since the task wants it so.\n") ||
		!strings.Contains(body, "Still open after 1 round at the minor findings") {
		t.Errorf("the body does not say what is left and why:\n%s", body)
	}
}

func TestTheApprovedRoundStandsForEveryRoundAtTheMinorFindingsAfterIt(t *testing.T) {
	approved := Round{Number: 2, Verified: "paged to page 2.", Proofs: []Proof{{Point: "it pages", Files: []string{"log.md"}}}}
	r := Report{Rounds: []Round{
		{Number: 1, Verified: "an older trial."},
		approved,
		{Number: 3, Minors: true, Verified: "ran go test."},
		{Number: 4, Minors: true, Verified: "ran go test."},
		{Number: 5, Minors: true, Verified: "ran go vet."},
	}}
	if got := r.Proven(); got.Number != 2 {
		t.Errorf("proven = round %d", got.Number)
	}
	if v, m := r.Verified(); v != "paged to page 2." || m != "ran go test.\nran go vet." {
		t.Errorf("verified = %q, %q", v, m)
	}
	r.Rounds = r.Rounds[:2]
	if got := r.Proven(); got.Number != 2 {
		t.Errorf("with no round at the minor findings, proven = round %d", got.Number)
	}
	if v, m := r.Verified(); v != "paged to page 2." || m != "" {
		t.Errorf("with no round at the minor findings, verified = %q, %q", v, m)
	}
}
