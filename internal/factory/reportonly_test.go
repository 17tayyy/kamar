package factory

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

const reportSays = `Production looks right but for the cache.\n- The cache never expires: cache.go:12.\nISSUES FOR LINEAR\n` +
	`[{\"title\":\"Expire the cache\",\"body\":\"It grows without end.\",\"team\":\"OPS\",\"labels\":[\"bug\",\"prod\"]}]`

func TestATaskOfReportEndsDoneWithItsReportWithoutGates(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", reportSays)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Review production and propose issues.",
		Gates: []gates.Gate{{Name: "never", Command: "false"}}, ReportOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || !r.ReportOnly || len(r.Rounds) != 1 || len(r.Rounds[0].Gates) != 0 || len(r.Commits) != 0 {
		t.Fatalf("report = %+v", r)
	}
	if r.Publishable() {
		t.Error("a task of report has nothing to publish")
	}
	if !strings.Contains(r.Written, "The cache never expires") || strings.Contains(r.Written, issuesMarker) {
		t.Errorf("the report kept is %q", r.Written)
	}
	if len(r.Issues) != 1 || r.Issues[0].Title != "Expire the cache" || r.Issues[0].Team != "OPS" ||
		!slices.Equal(r.Issues[0].Labels, []string{"bug", "prod"}) || r.Issues[0].Body != "It grows without end." {
		t.Errorf("issues = %+v", r.Issues)
	}
	impl, rev := fk.get(t, "prompt-1"), fk.get(t, "prompt-2")
	if !strings.Contains(impl, "ends with your report") || !strings.Contains(impl, "do not commit") || strings.Contains(impl, "Commit your work") {
		t.Errorf("the agent was told:\n%s", impl)
	}
	if !strings.Contains(rev, "The cache never expires") || !strings.Contains(rev, "Expire the cache") || !strings.Contains(rev, "changed nothing in it") {
		t.Errorf("the reviewer was told:\n%s", rev)
	}
}

func TestATaskOfReportDoesNotPublishWhatItsAgentChanged(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `echo changed >> README.md; echo new > notes.txt; echo kept > kept.txt && git add kept.txt && git commit --quiet -m kept`)
	fk.set(t, "says-1", "All is well.")
	src := source(t)
	r, err := fk.factory(t, false).Run(context.Background(), Task{Source: src, Text: "Review production.", ReportOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Publishable() || r.Rounds[0].CommittedBy {
		t.Fatalf("kamar took up what the agent left: %+v", r)
	}
	slices.Sort(r.Unpublished)
	if !slices.Equal(r.Unpublished, []string{"README.md", "kept.txt", "notes.txt"}) {
		t.Errorf("unpublished = %v", r.Unpublished)
	}
	if !slices.Equal(r.Commits, []string{"kept"}) {
		t.Errorf("commits = %v: kamar committed what the agent left", r.Commits)
	}
	if !r.Done() || r.Written != "All is well." {
		t.Errorf("report = %+v", r)
	}
}

func TestTheReviewerOfAReportHearsWhatTheAgentChanged(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `if grep -q changed README.md; then git checkout -- README.md; else echo changed >> README.md; fi`)
	fk.set(t, "says-1", "All is well.")
	fk.set(t, "says-3", "All is well, and README.md is back.")
	fk.set(t, "verdict-1", `{"summary":"It changed the repository.","findings":[{"file":"README.md","severity":"blocker","problem":"changed"}]}`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Review production.", ReportOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if first := fk.get(t, "prompt-2"); !strings.Contains(first, "changed the repository all the same") || !strings.Contains(first, "README.md") {
		t.Errorf("the reviewer was told:\n%s", first)
	}
	if fix := fk.get(t, "prompt-3"); !strings.Contains(fix, "found in your report") && !strings.Contains(fix, "read your report") {
		t.Errorf("the agent was asked again as:\n%s", fix)
	}
	if !r.Done() || len(r.Rounds) != 2 || len(r.Unpublished) != 0 || r.Written != "All is well, and README.md is back." {
		t.Errorf("report = %+v", r)
	}
}
