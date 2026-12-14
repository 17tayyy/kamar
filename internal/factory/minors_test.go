package factory

import (
	"context"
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
