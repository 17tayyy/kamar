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
	t.Parallel()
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
		d.Options[0].Do != DoSilence || d.Options[0].Effect != closingEffect(DoSilence, false) || d.Options[1].Do != DoNothing {
		t.Fatalf("the decision = %+v, question %q", d, r.Question)
	}
	if r.Done() {
		t.Error("a task that waits on its decision reads as done")
	}
	rev := fk.get(t, "prompt-2")
	for _, want := range []string{"Every claim carries its evidence", "The class of its verdict", "no fix on a hypothesis", "It changed nothing",
		"1. Silence it (recommended): " + closingEffect(DoSilence, false)} {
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

// An investigation whose agent gave no decision on the error still ends with one, kamar's, that picks nothing.
func TestAnInvestigationWithoutItsDecisionGetsKamars(t *testing.T) {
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
}

// A decision kamar cannot read, such as one whose option does resolve-next, goes back to the agent with why, in a round
// that does not count, and the one it writes again is the decision; it never waits for the user as a question of the
// agent's own, before its report is kept and reviewed.
func TestAnInvestigationWritesAnUnreadableDecisionAgain(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", `Verdict: test, high confidence, no longer happening\n\nThe smoke test.\nQUESTION FOR THE USER\n`+
		`{\"question\": \"What does kamar do with this error?\", \"options\": [{\"label\": \"Resolve it next\", \"do\": \"resolve-next\"}, `+
		`{\"label\": \"Leave it\", \"do\": \"nothing\"}], \"recommended\": 1}`)
	fk.set(t, "says-2", investigationSays)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Investigate the error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	again := fk.get(t, "prompt-2")
	if !strings.Contains(again, "kamar could not read the decision") || !strings.Contains(again, `resolve-next`) || !strings.Contains(again, DoResolveNext) {
		t.Errorf("the agent was sent back as:\n%s", again)
	}
	if !strings.Contains(fk.get(t, "prompt-3"), "1. Silence it (recommended)") {
		t.Errorf("the reviewer did not judge the decision written again:\n%s", fk.get(t, "prompt-3"))
	}
	last := r.Rounds[len(r.Rounds)-1]
	if last.Review == nil || !last.Review.Approved() || last.Asked != "" || !strings.HasPrefix(r.Written, "Verdict: test") ||
		r.Decision == nil || r.Decision.Options[0].Do != DoSilence {
		t.Errorf("report = %+v", r)
	}
	for _, rd := range r.Rounds {
		if rd.Asked != "" {
			t.Errorf("round %d waited on a question of the agent's own: %q", rd.Number, rd.Asked)
		}
	}
}

// Written wrong twice, even as a question of the agent's own with no "do" at all, the decision gives way to kamar's:
// the report is kept and reviewed all the same, by a reviewer told that kamar asks its own, so that one that takes a
// missing decision for a major finding does not send it back for it.
func TestAnInvestigationWhoseDecisionIsUnreadableTwiceGetsKamars(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "major-when", "None: it gave none")
	bad := `Verdict: unknown, low confidence, still happening\n\nThe logs are not reachable.\nQUESTION FOR THE USER\n` +
		`{\"question\": \"Which logs?\", \"options\": [{\"label\": \"prod\"}, {\"label\": \"staging\"}], \"recommended\": 1}`
	fk.set(t, "says-1", bad)
	fk.set(t, "says-2", bad)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Investigate the error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	last := r.Rounds[len(r.Rounds)-1]
	if last.Review == nil || last.Asked != "" || strings.Contains(r.Written, "QUESTION FOR THE USER") || !strings.HasPrefix(r.Written, "Verdict: unknown") {
		t.Errorf("report = %+v", r)
	}
	if r.Decision == nil || r.Decision.Question == "Which logs?" || r.Decision.Context != defaultClosing(false).Context {
		t.Errorf("the decision = %+v", r.Decision)
	}
	if rev := fk.get(t, "prompt-3"); !strings.Contains(rev, "kamar could not read the one it wrote, twice") ||
		!strings.Contains(rev, "That is not a finding on the report") || strings.Contains(rev, "None: it gave none") {
		t.Errorf("the reviewer was told:\n%s", rev)
	}
	if len(r.Rounds) != 2 || !last.Review.Approved() {
		t.Errorf("the reviewer sent the report back: %d rounds, last review %+v", len(r.Rounds), last.Review)
	}
}

// What kamar tells the user of an error's decision goes in the user's language.
func TestAnInvestigationsDecisionIsInTheUsersLanguage(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	fk.set(t, "says-1", `Veredicto: desconocido, confianza baja, sigue pasando\n\nLos logs no están a mano.`)
	f := fk.factory(t, true)
	f.Language = func() string { return "español" }
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Investiga el error.", ReportOnly: true, Investigates: true})
	if err != nil {
		t.Fatal(err)
	}
	d := r.Decision
	if d == nil || d.Question != "¿Qué hace kamar con este error?" || d.Options[2].Label != "Nada más" || d.Options[0].Effect != closingEffect(DoFix, true) {
		t.Errorf("the decision = %+v", d)
	}
	c, err := closingOf(`{"question": "¿Qué hago?", "options": [{"label": "Silenciarlo", "do": "silence"}, {"label": "Comentarlo", "do": "comment"}], "recommended": 1}`, true)
	if err != nil || c.Options[0].Effect != "kamar silencia el error en el tracker." || len(c.Options) != 3 || c.Options[2].Label != "Nada más" {
		t.Errorf("closing = %+v, %v", c, err)
	}
}

// The task that fixes an error fits a report whose fix is to log what was missing, as well as one that found the cause,
// in the user's language.
func TestTheTaskThatFixesAnErrorFitsAFixThatOnlyLogs(t *testing.T) {
	en := FixText("KeyError: 'plan'", "https://errors.example.com/issues/14", "Verdict: unknown.", false)
	for _, want := range []string{"Fix the error «KeyError: 'plan'»", "If it found the cause", "If the cause stayed unknown and it proposes to log what was missing, add that logging alone", "<report>\nVerdict: unknown.\n</report>"} {
		if !strings.Contains(en, want) {
			t.Errorf("the task lacks %q:\n%s", want, en)
		}
	}
	es := FixText("KeyError: 'plan'", "", "Veredicto: desconocido.", true)
	for _, want := range []string{"Arregla el error «KeyError: 'plan'»", "Si encontró la causa", "Si la causa quedó desconocida y propone registrar lo que faltaba, añade solo ese registro"} {
		if !strings.Contains(es, want) {
			t.Errorf("la tarea no dice %q:\n%s", want, es)
		}
	}
}

func TestClosingDecisionsTakeOnlyWhatKamarDoes(t *testing.T) {
	for _, bad := range []string{
		`{"question": "Q?", "options": [{"label": "a", "do": "restart"}, {"label": "b", "do": "nothing"}], "recommended": 1}`,
		`{"question": "Q?", "options": [{"label": "a", "do": "fix"}, {"label": "b", "do": "fix"}], "recommended": 1}`,
		`{"question": "Q?", "options": [{"label": "a"}, {"label": "b"}], "recommended": 1}`,
	} {
		if d, err := closingOf(bad, false); err == nil {
			t.Errorf("%s read as %+v", bad, d)
		}
	}
	if d, err := closingOf(`{'question': 'Q?', 'options': [{'label': 'Fix', 'do': 'fix'}, {'label': 'Comment', 'do': 'comment'}], 'recommended': 1}`, false); err != nil || d.Options[0].Do != DoFix {
		t.Errorf("in single quotes: %+v, %v", d, err)
	}
	d, err := closingOf(`{"question": "Q?", "options": [{"label": "Fix", "do": "FIX"}, {"label": "Comment", "do": "comment"}], "recommended": 2}`, false)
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
	if len(r.Rounds) != 2 || r.Decision == nil || r.Decision.Context != defaultClosing(false).Context ||
		slices.ContainsFunc(r.Decision.Options, func(o Option) bool { return o.Do == DoSilence }) {
		t.Errorf("the decision after the second round = %+v", r.Decision)
	}
}

func TestTheIssuesOfAReportAreWrittenForAnyoneOnlyWhenAnyoneReadsThem(t *testing.T) {
	t.Parallel()
	const told, held = "Name nothing internal in them", "Anything internal in the title or the body of one is a blocker"
	for name, c := range map[string]struct {
		public, marked, onGitHub bool
		want                     bool
	}{
		"public on GitHub":            {public: true, onGitHub: true, want: true},
		"marked public":               {marked: true, onGitHub: true, want: true},
		"private":                     {onGitHub: true},
		"public, its issues Linear's": {public: true},
	} {
		t.Run(name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", "true")
			fk.set(t, "says-1", reportSays)
			fk.set(t, "says-3", reportSays)
			fk.set(t, "verdict-1", `{"summary":"Vague.","findings":[{"file":"report","severity":"major","problem":"vague"}]}`)
			f := fk.factory(t, true)
			f.Visibility = func(context.Context, string) (bool, error) { return c.public, nil }
			r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Review production and propose issues.", ReportOnly: true,
				MarkedPublic: c.marked, GitHubIssues: c.onGitHub})
			if err != nil || !r.Done() || len(r.Rounds) != 2 {
				t.Fatalf("report = %+v, %v", r, err)
			}
			// The agent hears it in each round, and the reviewer holds the issues to it.
			for n, says := range map[string]string{"prompt-1": told, "prompt-2": held, "prompt-3": told} {
				if p := fk.get(t, n); strings.Contains(p, says) != c.want {
					t.Errorf("%s says it: %v\n%s", n, !c.want, p)
				}
			}
		})
	}
}
