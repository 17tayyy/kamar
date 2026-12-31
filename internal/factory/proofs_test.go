package factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

const doneTask = `feat: the pager pages

**Why**
It does not.

**Hecho cuando**
- The pager shows page 2.
- There are tests that:
  - the first page is 1;
  - the last one stops.
- ` + "`go test ./...`" + ` passes.

**Fuera**
- The footer.`

func TestThePointsOfWhenATaskIsDoneAreItsDoneWhenList(t *testing.T) {
	raw, err := os.ReadFile("testdata/points.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Text string
		Points     []string
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if got := donePoints(c.Text); !slices.Equal(got, c.Points) {
				t.Errorf("donePoints = %q, want %q", got, c.Points)
			}
		})
	}
}

func TestWhatPresentsThePointsReachesTheAgentAndIsNotOneToProve(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", proofsImplementer)
	fk.set(t, "says-1", fullMap)
	task := proofsTask(t)
	task.Text = strings.Replace(doneTask, "**Hecho cuando**", "**Hecho cuando**, con un test por caso:", 1)
	r, err := fk.factory(t, true).Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 || len(r.Rounds[0].Proofs) != 3 || r.Rounds[0].Proofs[0].Point != "The pager shows page 2." {
		t.Fatalf("report = %+v", r)
	}
	p := fk.get(t, "prompt-1")
	if !strings.Contains(p, "**Hecho cuando**, con un test por caso:\n") || !strings.Contains(p, "done when:\n1. The pager shows page 2.\n") {
		t.Errorf("the agent was asked:\n%s", p)
	}
}

func TestTheEvidenceMapIsReadFromTheReply(t *testing.T) {
	says, proofs := proofsOf("- Fixed the pager.\n\n**EVIDENCE MAP**\n1: go-test.txt, `before/run-01.txt`\n- 2. page.png\n3: not possible: it needs a phone\n\nVerified: ran it.")
	if says != "- Fixed the pager.\n\nVerified: ran it." {
		t.Errorf("says %q", says)
	}
	if len(proofs) != 3 || !slices.Equal(proofs[1].Files, []string{"go-test.txt", "before/run-01.txt"}) ||
		!slices.Equal(proofs[2].Files, []string{"page.png"}) || proofs[3].NotDone != "it needs a phone" || proofs[3].Files != nil {
		t.Errorf("proofs = %+v", proofs)
	}
	if _, none := proofsOf("Fixed it.\nVerified: ran it."); none != nil {
		t.Errorf("a reply without a map has one: %+v", none)
	}
}

// proofsImplementer leaves in each round's evidence go-test.txt, with something in it, and empty.txt, empty, and
// commits a change.
const proofsImplementer = `printf 'ok  pager\n' > "$KAMAR_EVIDENCE/go-test.txt"
: > "$KAMAR_EVIDENCE/empty.txt"
mkdir -p "$KAMAR_EVIDENCE/before" && printf 'FAIL\n' > "$KAMAR_EVIDENCE/before/run.txt"
echo change >> work.txt && git add work.txt && git commit --quiet -m work
`

const fullMap = `Fixed it.\n\nEVIDENCE MAP\n1: go-test.txt\n2: go-test.txt, before/run.txt\n3: not possible: CI runs after the pull request\n\nVerified: ran go test.`

func proofsTask(t *testing.T) Task {
	return Task{Source: source(t), Text: doneTask, Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
}

func TestAMapThatMissesAPointGoesBackToTheAgentWithoutAReview(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "implementer", proofsImplementer)
	fk.set(t, "says-1", `Fixed it.\n\nEVIDENCE MAP\n1: go-test.txt\n3: go-test.txt\n\nVerified: ran go test.`)
	fk.set(t, "says-2", fullMap)
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), proofsTask(t))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 || fk.get(t, "reviews") != "1\n" {
		t.Fatalf("report = %+v", r)
	}
	first := r.Rounds[0]
	if first.Review != nil || len(first.Unproven) != 1 || !strings.Contains(first.Unproven[0], `point 2, "There are tests that`) {
		t.Errorf("first round = review %v, unproven %q", first.Review, first.Unproven)
	}
	if first.Agent.Text != "Fixed it.\n\nVerified: ran go test." || first.Verified != "ran go test." {
		t.Errorf("the agent's summary keeps its map: %q", first.Agent.Text)
	}
	for _, n := range []string{"1", "2"} {
		if p := fk.get(t, "prompt-"+n); !strings.Contains(p, "2. There are tests that: the first page is 1; the last one stops.\n") || !strings.Contains(p, "EVIDENCE MAP") {
			t.Errorf("agent %s was not asked for its map:\n%s", n, p)
		}
	}
	fix := fk.get(t, "prompt-2")
	if !strings.Contains(fix, "kamar checked your evidence map") || !strings.Contains(fix, "the map cites no file for it") ||
		!strings.Contains(fix, EvidenceDir(f.Data, r.ID, 1)) {
		t.Errorf("the round went back as:\n%s", fix)
	}
	if second := r.Rounds[1]; second.Review == nil || second.Unproven != nil || len(second.Proofs) != 3 {
		t.Errorf("second round = %+v", second)
	}
}

func TestAMissingOrEmptyFileGoesBackToTheAgent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, cites, lack string }{
		{"missing", "page.png", "page.png is not in this round's evidence"},
		{"empty", "empty.txt", "empty.txt is empty"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", proofsImplementer)
			fk.set(t, "says-1", `Fixed it.\nEVIDENCE MAP\n1: go-test.txt, `+c.cites+`\n2: go-test.txt\n3: go-test.txt\nVerified: ran it.`)
			fk.set(t, "says-2", fullMap)
			r, err := fk.factory(t, true).Run(context.Background(), proofsTask(t))
			if err != nil {
				t.Fatal(err)
			}
			if !r.Done() || len(r.Rounds) != 2 || r.Rounds[0].Review != nil || fk.get(t, "reviews") != "1\n" {
				t.Fatalf("report = %+v", r)
			}
			if got := r.Rounds[0].Unproven; len(got) != 1 || !strings.Contains(got[0], "point 1") || !strings.HasSuffix(got[0], c.lack) {
				t.Errorf("unproven = %q", got)
			}
		})
	}
}

func TestAWholeMapReachesTheReviewer(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", proofsImplementer)
	fk.set(t, "says-1", fullMap)
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), proofsTask(t))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Unproven != nil {
		t.Fatalf("report = %+v", r)
	}
	want := []Proof{
		{Point: "The pager shows page 2.", Files: []string{"go-test.txt"}},
		{Point: "There are tests that: the first page is 1; the last one stops.", Files: []string{"go-test.txt", "before-run.txt"}},
		{Point: "`go test ./...` passes.", NotDone: "CI runs after the pull request"},
	}
	if got := r.Rounds[0].Proofs; len(got) != 3 || got[0].Point != want[0].Point || !slices.Equal(got[1].Files, want[1].Files) || got[2].NotDone != want[2].NotDone {
		t.Errorf("proofs = %+v", got)
	}
	dir := EvidenceDir(f.Data, r.ID, 1)
	rev := fk.get(t, "prompt-2")
	for _, s := range []string{"The agent's evidence map", dir, "1. The pager shows page 2.\n   go-test.txt\n",
		"   go-test.txt, before-run.txt\n", "   not possible: CI runs after the pull request\n", "judge whether it shows its point"} {
		if !strings.Contains(rev, s) {
			t.Errorf("the reviewer's prompt lacks %q:\n%s", s, rev)
		}
	}
	if args := fk.get(t, "args-2"); !strings.Contains(args, "--add-dir\n"+dir+"\n") {
		t.Errorf("the reviewer cannot read the evidence: %s", args)
	}
}

func TestATaskThatDoesNotSayWhenItIsDoneIsNotChecked(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", proofsImplementer)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Proofs != nil || r.Rounds[0].Unproven != nil || r.Rounds[0].Review == nil {
		t.Fatalf("report = %+v", r)
	}
	if p := fk.get(t, "prompt-1"); strings.Contains(p, "EVIDENCE MAP") {
		t.Errorf("the agent was asked for a map:\n%s", p)
	}
	if p := fk.get(t, "prompt-2"); strings.Contains(p, "evidence map") {
		t.Errorf("the reviewer got a map:\n%s", p)
	}
}

func TestAMapThatStillLacksAfterTheRoundsNeedsAPerson(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", proofsImplementer)
	r, err := fk.factory(t, true).Run(context.Background(), proofsTask(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.Done() || !r.NeedsHuman || len(r.Rounds) != 2 || r.Why != `the evidence map still lacks proofs after 2 rounds: point 1, "The pager shows page 2.": the map cites no file for it, nor says why it could not be shown (and 2 more)` {
		t.Errorf("report = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(fk.state, "reviews")); err == nil {
		t.Error("a reviewer read a change whose map lacked proofs")
	}
}

func TestTheMapCountsWithTheTrialsEvidence(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `if grep -q "Now try it end to end" "`+fk.state+`/prompt-$(cat "`+fk.state+`/count")"; then
	printf '# Log\nPaged.\n' > "$KAMAR_EVIDENCE/log.md"
else
	echo change >> work.txt && git add work.txt && git commit --quiet -m work
fi
`)
	fk.set(t, "says-1", `Fixed it.\nVerified: not run, the trial comes.`)
	fk.set(t, "says-2", `Tried it.\nEVIDENCE MAP\n1: log.md\n2: log.md\n3: log.md\nVerified: paged.`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: doneTask, Verify: "open the pager"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Unproven != nil || !slices.Equal(r.Rounds[0].Proofs[0].Files, []string{"log.md"}) {
		t.Fatalf("report = %+v", r)
	}
	if p := fk.get(t, "prompt-2"); !strings.Contains(p, "Now try it end to end") || !strings.Contains(p, "EVIDENCE MAP") {
		t.Errorf("the trial was not asked for the map:\n%s", p)
	}
	if tr := r.Rounds[0].Trial; tr == nil || tr.Turns != 2 || tr.Subtype != "success" {
		t.Errorf("the report does not keep the trial's run: %+v", tr)
	}
}

func TestTheMapNamesTheFilesAsTheEvidenceKeepsThem(t *testing.T) {
	dir := "/data/evidence/abc/1"
	rd := Round{Evidence: []EvidenceFile{{Name: "go-test.txt", Size: 3}, {Name: "before-run.txt", Size: 5}, {Name: "after-run-2.txt", Size: 4}},
		Flattened: []string{"before/run.txt: kept as before-run.txt", "after/run.txt: kept as after-run-2.txt"}}
	got := mapProofs([]string{"one"}, map[int]Proof{1: {Files: []string{dir + "/go-test.txt", "$KAMAR_EVIDENCE/before/run.txt", "after/run.txt", "gone/x.txt"}}}, rd, dir)
	if want := []string{"go-test.txt", "before-run.txt", "after-run-2.txt", "gone/x.txt"}; !slices.Equal(got[0].Files, want) {
		t.Errorf("files = %q, want %q", got[0].Files, want)
	}
	if lacks := unproven(got, rd, dir, false); len(lacks) != 1 || !strings.HasSuffix(lacks[0], "gone/x.txt is not in this round's evidence") {
		t.Errorf("unproven = %q", lacks)
	}
}
