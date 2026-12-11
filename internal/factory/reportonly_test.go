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

const investigationSays = `Verdict: test, high confidence, no longer happening\n\nThe error came from the smoke test: environment e2e.\n` +
	`QUESTION FOR THE USER\n{\"question\": \"What does kamar do with this error?\", \"context\": \"It is a test.\", ` +
	`\"options\": [{\"label\": \"Silence it\", \"effect\": \"I silence it.\", \"do\": \"silence\"}, {\"label\": \"Leave it\", \"do\": \"nothing\"}], \"recommended\": 1}`

// The decision an error's investigation ends with waits for the reviewer to approve the report; then the task waits on
// it, with what kamar does for each option, whatever the agent wrote.
func TestAnInvestigationOfAnErrorEndsWithItsDecisionOnceItsReportIsApproved(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", investigationSays)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Investigate the error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rounds) != 1 || r.Rounds[0].Review == nil || !r.Rounds[0].Review.Approved() {
		t.Fatalf("the report was not reviewed: %+v", r)
	}
	if !strings.HasPrefix(r.Written, "Verdict: test") || strings.Contains(r.Written, "QUESTION FOR THE USER") || strings.Contains(r.Written, `"do"`) {
		t.Errorf("the report kept is %q", r.Written)
	}
	d := r.Decision
	if d == nil || r.Question != d.Text() || r.Closing != nil || d.Recommended != 1 || len(d.Options) != 2 ||
		d.Options[0].Do != DoSilence || d.Options[0].Effect != closingEffects[DoSilence] || d.Options[1].Do != DoNothing {
		t.Fatalf("the decision = %+v, question %q", d, r.Question)
	}
	if r.Done() {
		t.Error("a task that waits on its decision reads as done")
	}
	rev := fk.get(t, "prompt-2")
	for _, want := range []string{"Every claim carries its evidence", "The class of its verdict", "no fix on a hypothesis", "It changed nothing",
		"1. Silence it (recommended): " + closingEffects[DoSilence]} {
		if !strings.Contains(rev, want) {
			t.Errorf("the reviewer was not told %q:\n%s", want, rev)
		}
	}
}

func TestAnInvestigationThatTheReviewerSendsBackIsAskedForItsDecisionAgain(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", `Verdict: our-bug, low confidence, still happening\n\nIt may be the cache.`)
	fk.set(t, "says-3", investigationSays)
	fk.set(t, "verdict-1", `{"summary":"No evidence.","findings":[{"file":"report","severity":"major","problem":"the cache is a guess"}]}`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Investigate the error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	if first := fk.get(t, "prompt-2"); !strings.Contains(first, "None: it gave none") {
		t.Errorf("the reviewer of a report with no decision was told:\n%s", first)
	}
	if again := fk.get(t, "prompt-3"); !strings.Contains(again, "QUESTION FOR THE USER") || !strings.Contains(again, `"do"`) {
		t.Errorf("the agent was asked again as:\n%s", again)
	}
	if len(r.Rounds) != 2 || r.Decision == nil || r.Decision.Options[0].Do != DoSilence {
		t.Errorf("report = %+v", r)
	}
}

// An investigation whose agent gave no decision on the error still ends with one, kamar's, that picks nothing; and a
// question whose options are not what kamar does is the agent's own, which waits for the user before any review.
func TestAnInvestigationWithoutItsDecisionGetsKamarsAndAQuestionStaysOne(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", `Verdict: unknown, low confidence, still happening\n\nThe logs are not reachable.`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Investigate the error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Decision == nil || r.Decision.Options[r.Decision.Recommended-1].Do != DoNothing || !slices.ContainsFunc(r.Decision.Options, func(o Option) bool { return o.Do == DoFix }) {
		t.Errorf("kamar's decision = %+v", r.Decision)
	}

	fk = newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", `Which environment do I read?\nQUESTION FOR THE USER\n{\"question\": \"Which logs?\", \"options\": [{\"label\": \"prod\"}, {\"label\": \"staging\"}], \"recommended\": 1}`)
	r, err = fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Investigate the error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Decision == nil || r.Decision.Question != "Which logs?" || r.Decision.Options[0].Do != "" || r.Rounds[0].Review != nil {
		t.Errorf("the agent's own question = %+v, review %+v", r.Decision, r.Rounds[0].Review)
	}
}

func TestClosingDecisionsTakeOnlyWhatKamarDoes(t *testing.T) {
	for _, bad := range []string{
		`{"question": "Q?", "options": [{"label": "a", "do": "restart"}, {"label": "b", "do": "nothing"}], "recommended": 1}`,
		`{"question": "Q?", "options": [{"label": "a", "do": "fix"}, {"label": "b", "do": "fix"}], "recommended": 1}`,
		`{"question": "Q?", "options": [{"label": "a"}, {"label": "b"}], "recommended": 1}`,
	} {
		if d, err := closingOf(bad); err == nil {
			t.Errorf("%s read as %+v", bad, d)
		}
	}
	d, err := closingOf(`{"question": "Q?", "options": [{"label": "Fix", "do": "FIX"}, {"label": "Comment", "do": "comment"}], "recommended": 2}`)
	if err != nil || len(d.Options) != 3 || d.Options[0].Do != DoFix || d.Options[2].Do != DoNothing || d.Recommended != 2 || !d.Options[1].Closes() {
		t.Errorf("closing = %+v, %v", d, err)
	}
}

// A round that the reviewer sent back and that gives no decision this time does not keep the one of the round before:
// the reviewer hears there is none, and the user gets kamar's own.
func TestAnInvestigationDoesNotKeepTheDecisionOfAnEarlierRound(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", investigationSays)
	fk.set(t, "says-3", `Verdict: unknown, low confidence, still happening\n\nThe smoke test does not explain the events in production.`)
	fk.set(t, "verdict-1", `{"summary":"Wrong class.","findings":[{"file":"report","severity":"major","problem":"events in production too"}]}`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Investigate the error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	if again := fk.get(t, "prompt-4"); !strings.Contains(again, "None: it gave none") || strings.Contains(again, "Silence it") {
		t.Errorf("the reviewer of the second report was told:\n%s", again)
	}
	if len(r.Rounds) != 2 || r.Decision == nil || r.Decision.Context != defaultClosing().Context ||
		slices.ContainsFunc(r.Decision.Options, func(o Option) bool { return o.Do == DoSilence }) {
		t.Errorf("the decision after the second round = %+v", r.Decision)
	}
}
