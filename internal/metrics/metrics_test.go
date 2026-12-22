package metrics

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

var (
	passed  = []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}}
	broken  = []gates.Outcome{{Gate: gates.Gate{Name: "test"}, ExitCode: 1}}
	approve = &factory.Review{Summary: "fine"}
	minor   = &factory.Review{Summary: "fine", Findings: []factory.Finding{{File: "a.go", Severity: "minor", Problem: "naming"}}}
	blocks  = &factory.Review{Summary: "no", Findings: []factory.Finding{{File: "a.go", Severity: "major", Problem: "bug"}}}
)

// monday is the start of the week the seeded tasks are in, Monday 16 November 2026.
var monday = time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)

func seeded(t *testing.T, id string, state store.State, rounds []factory.Round, why string) store.Task {
	t.Helper()
	data, err := json.Marshal(factory.Report{ID: id, Rounds: rounds, Why: why})
	if err != nil {
		t.Fatal(err)
	}
	created := monday.Add(10 * time.Hour)
	return store.Task{ID: id, Source: "/code/api", Text: "Task " + id + "\nmore", State: state, Report: data, WantsPR: true,
		Created: created, FirstStarted: created.Add(2 * time.Minute), Started: created.Add(2 * time.Minute),
		Finished: created.Add(32 * time.Minute), Worked: 30 * time.Minute}
}

func withPR(t store.Task) store.Task {
	t.PRNumber, t.PRURL = 7, "https://github.com/acme/api/pull/7"
	return t
}

func TestEachTaskSaysItsRoundsWhyAndWhoSteppedIn(t *testing.T) {
	cases := []struct {
		name          string
		in            Input
		reasons       []string
		firstPass     bool
		autonomous    bool
		interventions Interventions
		why           string
	}{
		{
			name:       "approved at the first round",
			in:         Input{Task: withPR(seeded(t, "first", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: approve}}, ""))},
			reasons:    []string{ForTask},
			firstPass:  true,
			autonomous: true,
		},
		{
			name: "with a round at the minor findings",
			in: Input{Task: withPR(seeded(t, "minors", store.Done, []factory.Round{
				{Number: 1, Gates: passed, Review: minor},
				{Number: 2, Minors: true, Gates: passed, Review: approve},
			}, ""))},
			reasons:    []string{ForTask, ForMinors},
			firstPass:  true,
			autonomous: true,
		},
		{
			name: "fixing the gates and then the reviewer's findings",
			in: Input{Task: withPR(seeded(t, "fixes", store.Done, []factory.Round{
				{Number: 1, Gates: broken},
				{Number: 2, Gates: passed, Review: blocks},
				{Number: 3, Gates: passed, Review: approve},
			}, ""))},
			reasons:    []string{ForTask, ForGates, ForReview},
			autonomous: true,
		},
		{
			name: "sent back for its evidence map before the review",
			in: Input{Task: withPR(seeded(t, "unproven", store.Done, []factory.Round{
				{Number: 1, Gates: passed, Unproven: []string{`point 2, "tests": the map cites no file for it`}},
				{Number: 2, Gates: passed, Review: approve},
			}, ""))},
			reasons:    []string{ForTask, ForEvidence},
			autonomous: true,
		},
		{
			name: "with findings a person gave back after it finished",
			in: Input{Task: withPR(seeded(t, "returned", store.Done, []factory.Round{
				{Number: 1, Gates: passed, Review: approve},
				{Number: 2, Told: "The button is still blue", Gates: passed, Review: approve},
			}, "")), Replies: []store.Reply{{After: store.Done, By: store.ByUser}}},
			reasons:       []string{ForTask, ForPerson},
			firstPass:     true,
			interventions: Interventions{After: 1, Total: 1},
		},
		{
			name: "with a question answered",
			in: Input{Task: withPR(seeded(t, "asked", store.Done, []factory.Round{
				{Number: 1, Asked: "Which of the two tables?"},
				{Number: 2, Told: "The new one", Gates: passed, Review: approve},
			}, "")), Replies: []store.Reply{{After: store.Waiting, By: store.ByUser}}},
			reasons:       []string{ForTask, ForPerson},
			interventions: Interventions{Answered: 1, Total: 1},
		},
		{
			name: "cut and gone on with",
			in: Input{Task: withPR(seeded(t, "cut", store.Done, []factory.Round{
				{Number: 1, Cut: true},
				{Number: 2, Told: "Go on", Gates: passed, Review: approve},
			}, "")), Replies: []store.Reply{{After: store.Failed, By: store.ByUser}}},
			reasons:       []string{ForTask, ForPerson},
			interventions: Interventions{Resumed: 1, Total: 1},
		},
		{
			name: "failed",
			in: func() Input {
				task := seeded(t, "failed", store.Failed, []factory.Round{{Number: 1}}, "")
				task.Error = "the agent did not finish: exit status 2"
				return Input{Task: task}
			}(),
			reasons: []string{ForTask},
			why:     "the agent did not finish: exit status 2",
		},
		{
			name: "needing a person once the rounds ran out",
			in: Input{Task: seeded(t, "stuck", store.NeedsHuman, []factory.Round{
				{Number: 1, Gates: broken}, {Number: 2, Gates: broken},
			}, "the gates still fail after 2 rounds")},
			reasons: []string{ForTask, ForGates},
			why:     "the gates still fail after 2 rounds",
		},
		{
			name:          "told something while it worked",
			in:            Input{Task: withPR(seeded(t, "said", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: approve}}, "")), Messages: 2},
			reasons:       []string{ForTask},
			firstPass:     true,
			interventions: Interventions{Said: 2, Total: 2},
		},
		{
			name: "gone on by kamar for its CI",
			in: Input{Task: withPR(seeded(t, "ci", store.Done, []factory.Round{
				{Number: 1, Gates: passed, Review: approve},
				{Number: 2, Told: "Kamar: the CI of your pull request #7 failed", Gates: passed, Review: approve},
			}, "")), Replies: []store.Reply{{After: store.Done, By: store.ByKamar}}},
			reasons:       []string{ForTask, ForKamar},
			firstPass:     true,
			autonomous:    true,
			interventions: Interventions{Kamar: 1},
		},
		{
			name: "gone on by kamar to catch up with a base it conflicts with",
			in: Input{Task: withPR(seeded(t, "base", store.Done, []factory.Round{
				{Number: 1, Gates: passed, Review: approve},
				{Number: 2, Told: "Kamar: the base of your pull request #7, main, moved on", Gates: passed, Review: approve},
			}, "")), Replies: []store.Reply{{After: store.Done, By: store.ByKamar}}},
			reasons:       []string{ForTask, ForBase},
			firstPass:     true,
			autonomous:    true,
			interventions: Interventions{Kamar: 1},
		},
		{
			name: "caught up with its base before kamar recorded who had it go on",
			in: Input{Task: withPR(seeded(t, "base-legacy", store.Done, []factory.Round{
				{Number: 1, Gates: passed, Review: approve},
				{Number: 2, Told: "Kamar: the base of your pull request #7, main, moved on", Gates: passed, Review: approve},
			}, ""))},
			reasons:       []string{ForTask, ForBase},
			firstPass:     true,
			autonomous:    true,
			interventions: Interventions{Kamar: 1},
		},
		{
			name: "done without the pull request it wanted",
			in: func() Input {
				task := seeded(t, "unpublished", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: approve}}, "")
				task.Error = "publishing: github said 422"
				return Input{Task: task}
			}(),
			reasons:   []string{ForTask},
			firstPass: true,
			why:       "publishing: github said 422",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := Measure(c.in, time.UTC)
			if !slices.Equal(m.Reasons, c.reasons) || m.Rounds != len(c.reasons) {
				t.Errorf("rounds = %d %v, want %v", m.Rounds, m.Reasons, c.reasons)
			}
			if m.FirstPass != c.firstPass || m.Autonomous != c.autonomous {
				t.Errorf("first pass %v autonomous %v, want %v %v", m.FirstPass, m.Autonomous, c.firstPass, c.autonomous)
			}
			if m.Interventions != c.interventions {
				t.Errorf("interventions = %+v, want %+v", m.Interventions, c.interventions)
			}
			if m.Why != c.why {
				t.Errorf("why = %q, want %q", m.Why, c.why)
			}
			if m.Task != "Task "+c.in.Task.ID || !m.Ended || m.Week != "2026-11-16" {
				t.Errorf("task %q ended %v week %s", m.Task, m.Ended, m.Week)
			}
		})
	}
}

func TestTasksOfBeforeRepliesWereRecordedSayWhoSteppedInFromTheirRounds(t *testing.T) {
	task := withPR(seeded(t, "old", store.Done, []factory.Round{
		{Number: 1, Asked: "Which table?"},
		{Number: 2, Told: "The new one", Cut: true},
		{Number: 3, Told: "Go on", Gates: passed, Review: approve},
		{Number: 4, Told: "Also the footer", Gates: passed, Review: approve},
		{Number: 5, Told: "Kamar: the CI of your pull request #7 failed on commit abc", Gates: passed, Review: approve},
	}, ""))
	// One reply recorded since: the last time it went on.
	m := Measure(Input{Task: task, Replies: []store.Reply{{After: store.Done, By: store.ByKamar}}}, time.UTC)
	want := Interventions{Answered: 1, Resumed: 1, After: 1, Total: 3, Kamar: 1}
	if m.Interventions != want {
		t.Errorf("interventions = %+v, want %+v", m.Interventions, want)
	}
	if !slices.Equal(m.Reasons, []string{ForTask, ForPerson, ForPerson, ForPerson, ForKamar}) {
		t.Errorf("reasons = %v", m.Reasons)
	}
}

func TestATaskSaysHowLongItWaitedWorkedAndTookToMerge(t *testing.T) {
	task := withPR(seeded(t, "timed", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: approve}}, ""))
	task.Started = task.Created.Add(time.Hour) // it went on later: its first start still says how long it waited
	m := Measure(Input{Task: task, Merged: task.Finished.Add(3 * time.Hour)}, time.UTC)
	if m.Queued == nil || *m.Queued != 120 || m.Worked == nil || *m.Worked != 1800 || m.ToMerge == nil || *m.ToMerge != 3*3600 {
		t.Errorf("queued %v worked %v to merge %v", m.Queued, m.Worked, m.ToMerge)
	}

	old := task
	old.FirstStarted, old.Worked, old.Finished = time.Time{}, 0, old.Started.Add(20*time.Minute)
	m = Measure(Input{Task: old}, time.UTC)
	if m.Queued == nil || *m.Queued != 3600 || m.Worked == nil || *m.Worked != 1200 || m.ToMerge != nil {
		t.Errorf("a task of before: queued %v worked %v to merge %v", m.Queued, m.Worked, m.ToMerge)
	}

	running := seeded(t, "running", store.Running, nil, "")
	running.Worked, running.Finished = 0, time.Time{}
	if m := Measure(Input{Task: running}, time.UTC); m.Ended || m.Worked != nil || m.Rounds != 0 {
		t.Errorf("a running task = %+v", m)
	}
}

func TestWeeksSumTheTasksOfEachRepositoryAndOfAll(t *testing.T) {
	now := monday.Add(3*24*time.Hour + 9*time.Hour) // Thursday
	first := withPR(seeded(t, "first", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: approve}}, ""))
	minors := withPR(seeded(t, "minors", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: minor}, {Number: 2, Minors: true, Gates: passed, Review: approve}}, ""))
	returned := withPR(seeded(t, "returned", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: approve}, {Number: 2, Told: "More", Gates: passed, Review: approve}}, ""))
	asked := seeded(t, "asked", store.Waiting, []factory.Round{{Number: 1, Asked: "Which?"}}, "")
	failed := seeded(t, "failed", store.Failed, []factory.Round{{Number: 1}}, "")
	failed.Error = "the agent did not finish: exit status 2"
	stuck := seeded(t, "stuck", store.NeedsHuman, []factory.Round{{Number: 1, Gates: broken}, {Number: 2, Gates: broken}, {Number: 3, Gates: broken}}, "the gates still fail after 3 rounds")
	stuck.Source = "/code/web"
	queued := seeded(t, "queued", store.Queued, nil, "")
	backlog := seeded(t, "backlog", store.Backlog, nil, "")
	lastWeek := withPR(seeded(t, "lastweek", store.Done, []factory.Round{{Number: 1, Gates: broken}, {Number: 2, Gates: passed, Review: approve}}, ""))
	lastWeek.Created = monday.Add(-2 * 24 * time.Hour)
	tooOld := seeded(t, "old", store.Done, nil, "")
	tooOld.Created = monday.Add(-15 * 24 * time.Hour)

	repoOf := func(t store.Task) string {
		if t.Source == "/code/web" {
			return "acme/web"
		}
		return "acme/api"
	}
	var ins []Input
	for _, task := range []store.Task{first, minors, returned, asked, failed, stuck, queued, backlog, lastWeek, tooOld} {
		in := Input{Task: task, Repo: repoOf(task)}
		switch task.ID {
		case "returned":
			in.Replies = []store.Reply{{After: store.Done, By: store.ByUser}}
		case "first":
			in.Merged = first.Finished.Add(2 * time.Hour)
		case "minors":
			in.Merged = minors.Finished.Add(4 * time.Hour)
		}
		ins = append(ins, in)
	}

	rep := Weekly(ins, now, 2, time.UTC)
	if !slices.Equal(rep.Weeks, []string{"2026-11-16", "2026-11-09"}) {
		t.Fatalf("weeks = %v", rep.Weeks)
	}
	if len(rep.Tasks) != 8 {
		t.Errorf("%d tasks, want the 8 of the two weeks", len(rep.Tasks))
	}
	var all, api, web, before *Summary
	for i, s := range rep.Summaries {
		switch {
		case s.Week == "2026-11-16" && s.Repo == "":
			all = &rep.Summaries[i]
		case s.Week == "2026-11-16" && s.Repo == "acme/api":
			api = &rep.Summaries[i]
		case s.Week == "2026-11-16" && s.Repo == "acme/web":
			web = &rep.Summaries[i]
		case s.Week == "2026-11-09" && s.Repo == "":
			before = &rep.Summaries[i]
		}
	}
	if all == nil || api == nil || web == nil || before == nil || rep.Summaries[0].Repo != "" {
		t.Fatalf("summaries = %+v", rep.Summaries)
	}
	// Seven tasks this week, five of them ended, without the queued one and the one that waits for an answer: first
	// and minors went without anyone, returned had a person.
	if all.Tasks != 7 || all.Ended != 5 || all.Autonomous != 2 || *all.AutonomousRate != 2.0/5 {
		t.Errorf("autonomous %d of %d (%d tasks), rate %v", all.Autonomous, all.Ended, all.Tasks, *all.AutonomousRate)
	}
	if all.FirstPass != 3 || *all.FirstPassRate != 0.6 {
		t.Errorf("first pass %d, rate %v", all.FirstPass, *all.FirstPassRate)
	}
	// Rounds of the ended ones: 1, 2, 2, 1, 3.
	if *all.MedianRounds != 2 {
		t.Errorf("median rounds %v", *all.MedianRounds)
	}
	if all.Done != 3 || all.Waiting != 1 || all.Failed != 1 || all.NeedsHuman != 1 {
		t.Errorf("done %d waiting %d failed %d needs human %d", all.Done, all.Waiting, all.Failed, all.NeedsHuman)
	}
	wantWhys := []Why{{State: "failed", Code: "agentFailed", Why: "the agent did not finish", N: 1}, {State: "needs_human", Code: "gates", Why: "the gates still fail after N rounds", N: 1}}
	if !slices.Equal(all.Whys, wantWhys) {
		t.Errorf("whys = %+v", all.Whys)
	}
	if all.Interventions != (Interventions{After: 1, Total: 1}) || all.Intervened != 1 {
		t.Errorf("interventions %+v on %d tasks", all.Interventions, all.Intervened)
	}
	if all.Merged != 2 || *all.MedianMerge != 3*3600 {
		t.Errorf("merged %d, median %v", all.Merged, *all.MedianMerge)
	}
	if all.Rounds[ForTask] != 6 || all.Rounds[ForMinors] != 1 || all.Rounds[ForPerson] != 1 || all.Rounds[ForGates] != 2 {
		t.Errorf("round reasons %v", all.Rounds)
	}
	if *all.MedianQueued != 120 || *all.MedianWorked != 1800 {
		t.Errorf("queued %v worked %v", *all.MedianQueued, *all.MedianWorked)
	}
	if web.Tasks != 1 || web.NeedsHuman != 1 || *web.AutonomousRate != 0 || api.Tasks != 6 || api.Autonomous != 2 {
		t.Errorf("web %+v, api %+v", web, api)
	}
	if before.Tasks != 1 || before.Autonomous != 1 || before.FirstPass != 0 || *before.MedianRounds != 2 {
		t.Errorf("the week before = %+v", before)
	}
}

func TestWeeksStartOnMondayWhereKamarIs(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip(err)
	}
	// Sunday 23:30 UTC is already Monday in Madrid.
	at := time.Date(2026, 11, 22, 23, 30, 0, 0, time.UTC)
	if got := WeekOf(at, madrid).Format(time.DateOnly); got != "2026-11-23" {
		t.Errorf("in Madrid: %s", got)
	}
	if got := WeekOf(at, time.UTC).Format(time.DateOnly); got != "2026-11-16" {
		t.Errorf("in UTC: %s", got)
	}
}

func TestReasonsCountTogetherWithoutWhatIsTheirOwn(t *testing.T) {
	for in, want := range map[string]string{
		"the gates still fail after 3 rounds":     "the gates still fail after N rounds",
		"the agent did not finish: exit status 2": "the agent did not finish",
		"publishing: github: 422 Unprocessable":   "publishing",
		"":                                        "unknown",
		"the reviewer gave no verdict: no JSON\nmore of it here": "the reviewer gave no verdict",
	} {
		if got := Reason(in); got != want {
			t.Errorf("Reason(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAnsweringATaskThatWaitsDoesNotRaiseTheRates(t *testing.T) {
	alone := Measure(Input{Task: withPR(seeded(t, "alone", store.Done, []factory.Round{{Number: 1, Gates: passed, Review: approve}}, ""))}, time.UTC)
	stuck := Measure(Input{Task: seeded(t, "stuck", store.NeedsHuman, []factory.Round{{Number: 1, Gates: broken}}, "the gates still fail after 1 rounds")}, time.UTC)
	asked := []factory.Round{{Number: 1, Asked: "Which?"}}
	waits := Measure(Input{Task: seeded(t, "asked", store.Waiting, asked, "")}, time.UTC)
	answered := Measure(Input{Task: seeded(t, "asked", store.Queued, asked, ""), Replies: []store.Reply{{After: store.Waiting, By: store.ByUser}}}, time.UTC)
	if waits.Ended || answered.Ended {
		t.Fatalf("a task that waits ended %v, answered %v", waits.Ended, answered.Ended)
	}
	before := Summarize("", "2026-11-16", []Task{alone, stuck, waits})
	after := Summarize("", "2026-11-16", []Task{alone, stuck, answered})
	if *before.AutonomousRate != 0.5 || *after.AutonomousRate != 0.5 || *before.FirstPassRate != *after.FirstPassRate || before.Ended != 2 {
		t.Errorf("before answering %d ended, rate %v; after %v", before.Ended, *before.AutonomousRate, *after.AutonomousRate)
	}
	if before.Waiting != 1 || after.Waiting != 0 || after.Interventions.Answered != 1 || after.Intervened != 1 {
		t.Errorf("before: waiting %d; after: waiting %d, %+v", before.Waiting, after.Waiting, after.Interventions)
	}
}

func TestTrustCountsWhatThePlannerMadeOfTheIssues(t *testing.T) {
	plannedAs := func(task store.Task, p *factory.Plan) store.Task {
		var r factory.Report
		if err := json.Unmarshal(task.Report, &r); err != nil {
			t.Fatal(err)
		}
		r.Plan = p
		task.Report, _ = json.Marshal(r)
		return task
	}
	ready := &factory.Plan{Verdict: factory.PlanReady, Text: "Fix it\n\n**Why**\nx", Agent: ran(0.2, agent.Tokens{})}
	waited := &factory.Plan{Verdict: factory.PlanReady, Text: "Fix it", Waited: true, Answers: []string{"yes"}}
	waits := &factory.Plan{Verdict: factory.PlanDecision, Questions: []string{"Which?"}, Waited: true}
	round := []factory.Round{{Number: 1, Gates: passed, Review: approve}}
	ins := []Input{
		{Task: withPR(plannedAs(seeded(t, "alone", store.Done, round, ""), ready))},
		{Task: plannedAs(seeded(t, "short", store.NeedsHuman, round, "the gates still fail after 2 rounds"), ready)},
		{Task: withPR(plannedAs(seeded(t, "answered", store.Done, round, ""), waited)), Replies: []store.Reply{{After: store.Waiting, By: store.ByUser}}},
		{Task: plannedAs(seeded(t, "waits", store.Waiting, nil, ""), waits)},
		{Task: withPR(seeded(t, "unplanned", store.Done, round, ""))},
	}
	rep := Weekly(ins, monday.Add(48*time.Hour), 1, time.UTC)
	s := rep.Summaries[0]
	if s.PlannedReady != 2 || s.PlannedAlone != 1 || s.PlannedWaited != 2 {
		t.Errorf("ready %d, alone %d, waited %d", s.PlannedReady, s.PlannedAlone, s.PlannedWaited)
	}
	for _, m := range rep.Tasks {
		want := map[string]string{"alone": PlanReady, "short": PlanReady, "answered": PlanWaited, "waits": PlanWaited}[m.ID]
		if m.Plan != want {
			t.Errorf("%s: plan %q, want %q", m.ID, m.Plan, want)
		}
		if m.ID == "alone" && (len(m.Cost.Parts) == 0 || m.Cost.Parts[0].Part != PartPlan || m.Cost.Parts[0].USD != 0.2) {
			t.Errorf("the planner's cost: %+v", m.Cost.Parts)
		}
	}
}

// A task its computer cut twice in the round kamar had go on waits for a person: the one who has it go on resumes it,
// as one who has a failed or cancelled task go on does.
func TestAPersonWhoHasATaskCutTwiceGoOnResumesIt(t *testing.T) {
	task := withPR(seeded(t, "cut", store.Done, []factory.Round{
		{Number: 1, Cut: true},
		{Number: 2, Told: store.ComputerBack, Cut: true},
		{Number: 3, Told: "The user chose: Go on where it was", Gates: passed, Review: approve},
	}, ""))
	m := Measure(Input{Task: task, Replies: []store.Reply{{After: store.Running, By: store.ByKamar}, {After: store.NeedsHuman, By: store.ByUser}}}, time.UTC)
	if want := (Interventions{Resumed: 1, Total: 1, Kamar: 1}); m.Interventions != want {
		t.Errorf("interventions = %+v, want %+v", m.Interventions, want)
	}
}

// kamar had a task go on that only wrote its pull request, as its reviewer had approved its round, and the user then
// asked for a change: the round the change took is the user's, though kamar's going on before it had no round.
func TestTheRoundAPersonAsksForAfterKamarOnlyWroteThePullRequestIsTheirs(t *testing.T) {
	task := withPR(seeded(t, "finished", store.Done, []factory.Round{
		{Number: 1, Gates: passed, Review: approve},
		{Number: 2, Told: "Rename the flag to --dry", Gates: passed, Review: approve},
	}, ""))
	m := Measure(Input{Task: task, Replies: []store.Reply{
		{After: store.Running, By: store.ByKamar, Round: 2},
		{After: store.Done, By: store.ByUser, Round: 2},
	}}, time.UTC)
	if want := []string{ForTask, ForPerson}; !slices.Equal(m.Reasons, want) {
		t.Errorf("reasons = %v, want %v", m.Reasons, want)
	}
	if want := (Interventions{After: 1, Total: 1, Kamar: 1}); m.Interventions != want {
		t.Errorf("interventions = %+v, want %+v", m.Interventions, want)
	}
}

// A task kamar had go on after its computer stopped, cut again before the round that went on said anything, waits for a
// person, who has it go on: that resumes it, though kamar's going on had no round of its own.
func TestAPersonWhoHasATaskCutBeforeItWentOnGoOnResumesIt(t *testing.T) {
	task := withPR(seeded(t, "cut", store.Done, []factory.Round{
		{Number: 1, Cut: true},
		{Number: 2, Told: "The user chose: Go on where it was", Gates: passed, Review: approve},
	}, ""))
	m := Measure(Input{Task: task, Replies: []store.Reply{
		{After: store.Running, By: store.ByKamar, Round: 2},
		{After: store.NeedsHuman, By: store.ByUser, Round: 2},
	}}, time.UTC)
	if want := (Interventions{Resumed: 1, Total: 1, Kamar: 1}); m.Interventions != want {
		t.Errorf("interventions = %+v, want %+v", m.Interventions, want)
	}
	if want := []string{ForTask, ForPerson}; !slices.Equal(m.Reasons, want) {
		t.Errorf("reasons = %v, want %v", m.Reasons, want)
	}
}

// A user who has a task go on once Claude Code is signed in again, after a round of fixes it could not run, is counted
// once: the round that could not run is dropped, so the one before the round the reply was kept for heard it.
func TestAReplyHeardByTheRoundBeforeTheOneItWasKeptForCountsOnce(t *testing.T) {
	task := withPR(seeded(t, "signed-in", store.Done, []factory.Round{
		{Number: 1, Gates: passed, Review: approve},
		{Number: 2, Told: "Go on", Gates: passed, Review: approve},
	}, ""))
	m := Measure(Input{Task: task, Replies: []store.Reply{{After: store.NeedsHuman, By: store.ByUser, Round: 3}}}, time.UTC)
	if want := (Interventions{After: 1, Total: 1}); m.Interventions != want {
		t.Errorf("interventions = %+v, want %+v", m.Interventions, want)
	}
	if want := []string{ForTask, ForPerson}; !slices.Equal(m.Reasons, want) {
		t.Errorf("reasons = %v, want %v", m.Reasons, want)
	}
}

// The same, when a round of kamar's own came after the one that heard the user: it is kamar's, and the user's reply
// still counts once.
func TestAReplyHeardByTheRoundBeforeKamarsOwnCountsOnce(t *testing.T) {
	task := withPR(seeded(t, "signed-in-then-ci", store.Done, []factory.Round{
		{Number: 1, Gates: passed, Review: approve},
		{Number: 2, Told: "Go on", Gates: passed, Review: approve},
		{Number: 3, Told: "Kamar: the CI of the pull request failed", Gates: passed, Review: approve},
	}, ""))
	m := Measure(Input{Task: task, Replies: []store.Reply{
		{After: store.NeedsHuman, By: store.ByUser, Round: 3},
		{After: store.Done, By: store.ByKamar, Round: 3},
	}}, time.UTC)
	if want := (Interventions{After: 1, Total: 1, Kamar: 1}); m.Interventions != want {
		t.Errorf("interventions = %+v, want %+v", m.Interventions, want)
	}
}

func TestALeanReportMeasuresTheSameWithoutTheLongTexts(t *testing.T) {
	const long = "a long text that nobody measures"
	loud := func(usd float64) *agent.Result {
		r := runPtr(usd, tokens(1))
		r.Text, r.Structured = long, json.RawMessage(`"`+long+`"`)
		r.Agent, r.Model, r.Effort = "claude", "opus", "high"
		return r
	}
	gate := []gates.Outcome{{Gate: gates.Gate{Name: "test"}, Output: long}}
	first := reviewed(blocks, 0.25, tokens(1))
	first.Agent, first.Log = *loud(0.25), long
	whole, err := json.Marshal(factory.Report{ID: "one", Commits: []string{"c"}, DiffStat: long, Description: long, PRText: long,
		Log: []repo.Made{{Subject: long}}, Changes: []repo.Change{{Path: long}}, Setup: &gates.Outcome{Output: long},
		Plan: &factory.Plan{Verdict: factory.PlanReady, Agent: *loud(0.75)}, Learn: loud(0.2), Describe: loud(0.1), NoteReview: loud(0.3),
		Learned: []memory.Lesson{{Name: "a-pitfall"}},
		Rounds: []factory.Round{
			{Number: 1, Agent: *loud(2), Log: long, Gates: passed, Tried: true, Trial: loud(0.5), Verified: "Verified: opened it", Review: first,
				Changes: []repo.Change{{Path: long}}},
			{Number: 2, Agent: *loud(1), Gates: gate},
			{Number: 3, Agent: *loud(1), Gates: passed, Told: "The new one", Review: reviewed(approve, 0.25, tokens(1))},
		}})
	if err != nil {
		t.Fatal(err)
	}
	lean := Lean(whole)
	if strings.Contains(string(lean), long) {
		t.Errorf("the lean report keeps a long text: %s", lean)
	}
	now := monday.Add(48 * time.Hour)
	measured := func(report json.RawMessage) string {
		task := withPR(seeded(t, "one", store.Done, nil, ""))
		task.Report = report
		ins := []Input{{Task: task, Repo: "acme/shop", Learned: []store.LearnedNote{{Name: "a-pitfall"}}}}
		rep := Weekly(ins, now, 2, time.UTC)
		rep.Agents, rep.Configs = AgentsOf(ins, rep.Weeks[0], time.UTC), ConfigsOf(ins, rep.Weeks, time.UTC)
		rep.Brain = BrainUse(ins, BrainIn{Files: shopBrain, Since: monday, Now: now, UnusedWeeks: 4, RepeatScore: 6})
		data, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if a, b := measured(whole), measured(lean); a != b {
		t.Errorf("the lean report measures\n%s\nand the whole one\n%s", b, a)
	}
	for _, odd := range []string{"", "not a report"} {
		if got := Lean(json.RawMessage(odd)); string(got) != odd {
			t.Errorf("Lean(%q) = %q", odd, got)
		}
	}
}
