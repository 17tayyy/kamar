package metrics

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestWhatEachAgentCostAddsUpToTheWeek(t *testing.T) {
	now := monday.Add(3*24*time.Hour + 9*time.Hour)
	blocker := &factory.Review{Summary: "breaks login", Findings: []factory.Finding{{File: "a.go", Severity: "blocker", Problem: "nil"}}}
	planned := func(task store.Task, p factory.Plan) store.Task {
		var r factory.Report
		if err := json.Unmarshal(task.Report, &r); err != nil {
			t.Fatal(err)
		}
		r.Plan = &p
		r.Learn, r.Learned = runPtr(0.2, tokens(1)), []memory.Lesson{{Name: "a-pitfall"}}
		r.NoteReview = runPtr(0.3, tokens(1))
		data, _ := json.Marshal(r)
		task.Report = data
		return task
	}
	twice := planned(withPR(seeded(t, "twice", store.Done, []factory.Round{
		{Number: 1, Agent: ran(2, tokens(1)), Gates: passed, Tried: true, Verified: "Verified: opened the page", Trial: runPtr(0.5, tokens(1)),
			Review: reviewed(blocker, 0.25, tokens(1))},
		{Number: 2, Agent: ran(1, tokens(1)), Gates: passed, Review: reviewed(minor, 0.25, tokens(1))},
		{Number: 3, Minors: true, Agent: ran(0.5, tokens(1)), Gates: passed, Review: reviewed(approve, 0.25, tokens(1))},
	}, "")), factory.Plan{Verdict: factory.PlanReady, Text: "Do it", Agent: ran(0.75, tokens(1))})
	short := seeded(t, "short", store.NeedsHuman, []factory.Round{
		{Number: 1, Agent: ran(1.125, tokens(1)), Gates: broken},
		{Number: 2, Agent: ran(0.333333, tokens(1)), Gates: broken},
	}, "the gates still fail")
	old := seeded(t, "old", store.Done, []factory.Round{{Number: 1, Agent: ran(9, tokens(1)), Gates: passed}}, "")
	old.Created = monday.Add(-3 * 24 * time.Hour)
	ins := []Input{
		{Task: twice, Repo: "acme/api", Learned: []store.LearnedNote{{Name: "a-pitfall", Outcome: store.NoteKept, At: twice.Finished}}},
		{Task: short, Repo: "acme/web"},
		{Task: old, Repo: "acme/api"},
	}

	rep := Weekly(ins, now, 2, time.UTC)
	week := rep.Summaries[0]
	agents := AgentsOf(ins, rep.Weeks[0], time.UTC)
	by := map[string]Agent{}
	sum := 0.0
	for _, a := range agents {
		by[a.Agent] = a
		sum += a.USD
	}
	if len(agents) != len(agentOrder) {
		t.Fatalf("agents = %+v", agents)
	}
	if math.Abs(sum-week.CostUSD) > 1e-6 || week.CostUSD == 0 {
		t.Errorf("the agents cost $%v, the week $%v", sum, week.CostUSD)
	}
	parts := 0.0
	for _, v := range week.CostParts {
		parts += v
	}
	if math.Abs(sum-parts) > 1e-6 {
		t.Errorf("the agents cost $%v, the parts of the week $%v", sum, parts)
	}

	if a := by[AgentTask]; a.USD != dollars(2+1+0.5+1.125+0.333333) || a.Tasks != 2 || a.Counts["rounds"] != 5 || a.Counts["extra"] != 3 ||
		a.Counts["short"] != 1 || len(a.Repos) != 2 {
		t.Errorf("agent of the task = %+v", a)
	}
	if a := by[AgentPlan]; a.USD != 0.75 || a.Counts[PlanReady] != 1 || len(a.Latest) != 1 || a.Latest[0].Verdict != PlanReady {
		t.Errorf("planner = %+v", a)
	}
	if a := by[AgentTrial]; a.USD != 0.5 || a.Counts["tried"] != 1 || a.Latest[0].Text != "opened the page" {
		t.Errorf("trial = %+v", a)
	}
	r := by[AgentReviewer]
	if r.USD != 0.75 || r.Counts["reviewed"] != 3 || r.Counts["sent_back"] != 1 || r.Counts["minors"] != 1 || r.Counts["approved"] != 1 {
		t.Errorf("reviewer = %+v", r)
	}
	if len(r.Latest) != 3 || r.Latest[0].Round != 3 || r.Latest[0].Verdict != "approved" || r.Latest[2].Text != "breaks login" || r.Latest[2].N != 1 {
		t.Errorf("reviewer's latest = %+v", r.Latest)
	}
	if a := by[AgentLearn]; a.USD != 0.2 || a.Counts["proposed"] != 1 || a.Latest[0].Text != "a-pitfall" {
		t.Errorf("learn = %+v", a)
	}
	if a := by[AgentNotes]; a.USD != 0.3 || a.Counts[store.NoteKept] != 1 || a.Latest[0].Task != "a-pitfall" {
		t.Errorf("reviewer of the notes = %+v", a)
	}
}

func TestAReviewThatDidNotFinishGaveNoVerdict(t *testing.T) {
	if got, said := reviewVerdict(&factory.Review{}); got != "no_verdict" || said != "the reviewer did not finish" {
		t.Errorf("verdict = %q, %q", got, said)
	}
}

func TestAFindingASecondReadingDidNotConfirmIsNoMinor(t *testing.T) {
	dropped := factory.Finding{File: "a.go", Severity: "minor", Problem: "a nil map", Was: "blocker", Unconfirmed: "a.go:3 checks it"}
	typo := factory.Finding{File: "a.go", Severity: "minor", Problem: "a typo"}
	for want, findings := range map[string][]factory.Finding{"approved": {dropped}, "minors": {dropped, typo}} {
		if got, _ := reviewVerdict(&factory.Review{Summary: "Fine.", Findings: findings}); got != want {
			t.Errorf("verdict = %q, not %q, with %+v", got, want, findings)
		}
	}
}
