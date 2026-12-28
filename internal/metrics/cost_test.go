package metrics

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

func ran(usd float64, tk agent.Tokens) agent.Result {
	return agent.Result{Subtype: "success", Turns: 3, CostUSD: usd, Tokens: tk}
}

func runPtr(usd float64, tk agent.Tokens) *agent.Result {
	r := ran(usd, tk)
	return &r
}

func reviewed(rv *factory.Review, usd float64, tk agent.Tokens) *factory.Review {
	c := *rv
	c.Agent = ran(usd, tk)
	return &c
}

func tokens(n int64) agent.Tokens {
	return agent.Tokens{Input: n, Output: 10 * n, CacheWrite: 100 * n, CacheRead: 1000 * n}
}

func TestATaskCostsWhatAllItsPartsCost(t *testing.T) {
	task := withPR(seeded(t, "whole", store.Done, []factory.Round{
		{Number: 1, Agent: ran(2, tokens(1)), Gates: broken},
		{Number: 2, Agent: ran(1, tokens(2)), Gates: passed, Trial: runPtr(0.5, tokens(3)), Review: reviewed(minor, 0.25, tokens(4))},
		{Number: 3, Minors: true, Agent: ran(0.5, tokens(5)), Gates: passed, Unproven: []string{"1: no file"}},
		{Number: 4, Agent: ran(0.125, tokens(6)), Gates: passed, Trial: runPtr(0.25, tokens(7)), Review: reviewed(approve, 0.25, tokens(8))},
		{Number: 5, Told: "Kamar: the CI of your pull request #7 failed on commit abc", Agent: ran(1.5, tokens(9)), Gates: passed,
			Trial: runPtr(0.5, tokens(10)), Review: reviewed(approve, 0.25, tokens(11))},
	}, ""))
	in := Input{Task: task, Replies: []store.Reply{{After: store.Done, By: store.ByKamar}}}
	c := CostOf(in)

	want := []Part{
		{Part: ForTask, Runs: 1, USD: 2, Tokens: &agent.Tokens{Input: 1, Output: 10, CacheWrite: 100, CacheRead: 1000}},
		{Part: ForGates, Runs: 1, USD: 1, Tokens: ptr(tokens(2))},
		{Part: ForEvidence, Runs: 1, USD: 0.125, Tokens: ptr(tokens(6))},
		{Part: ForMinors, Runs: 1, USD: 0.5, Tokens: ptr(tokens(5))},
		{Part: ForKamar, Runs: 1, USD: 1.5, Tokens: ptr(tokens(9))},
		{Part: PartTrial, Runs: 3, USD: 1.25, Tokens: ptr(tokens(3 + 7 + 10))},
		{Part: PartReviewer, Runs: 3, USD: 0.75, Tokens: ptr(tokens(4 + 8 + 11))},
	}
	if len(c.Parts) != len(want) {
		t.Fatalf("parts = %+v", c.Parts)
	}
	for i, p := range c.Parts {
		if p.Part != want[i].Part || p.Runs != want[i].Runs || p.USD != want[i].USD || p.Tokens == nil || *p.Tokens != *want[i].Tokens {
			t.Errorf("part %d = %+v (tokens %+v), want %+v (tokens %+v)", i, p, p.Tokens, want[i], want[i].Tokens)
		}
	}
	if c.USD != 7.125 || c.Tokens == nil || *c.Tokens != tokens(66) {
		t.Errorf("the whole task = $%v, tokens %+v", c.USD, c.Tokens)
	}
	if m := Measure(in, time.UTC); m.Cost.USD != c.USD {
		t.Errorf("measured, it costs $%v", m.Cost.USD)
	}
}

func TestTheLearningCountsAndACutRoundWithoutResultDoesNot(t *testing.T) {
	r := factory.Report{Rounds: []factory.Round{
		{Number: 1, Agent: ran(1, tokens(1)), Gates: passed, Review: reviewed(approve, 0.5, tokens(1))},
		{Number: 2, Told: "Also the footer", Cut: true},
	}, Learn: runPtr(0.25, agent.Tokens{})}
	c := costOf(r, []string{ForTask, ForPerson})
	names := []string{}
	for _, p := range c.Parts {
		names = append(names, p.Part)
	}
	if c.USD != 1.75 || !slices.Equal(names, []string{ForTask, PartReviewer, PartLearn}) || c.Parts[2].Tokens != nil {
		t.Errorf("cost = %+v", c)
	}
}

func TestATaskOfBeforeKamarKeptTokensCountsWithItsCostAlone(t *testing.T) {
	task := withPR(seeded(t, "old", store.Done, nil, ""))
	// A report as kamar kept them before: each run's total_cost_usd, no tokens, no trial run.
	task.Report = []byte(`{"ID":"old","Rounds":[` +
		`{"Number":1,"Agent":{"SessionID":"s","Subtype":"success","IsError":false,"Text":"Did it.","Turns":9,"CostUSD":1.5,"Denials":0,"Duration":1000},` +
		`"Gates":[{"Gate":{"Name":"test","Command":"go test"},"OK":false,"ExitCode":1}],"Tried":false},` +
		`{"Number":2,"Agent":{"SessionID":"s","Subtype":"success","Text":"Fixed.","Turns":4,"CostUSD":2},` +
		`"Gates":[{"Gate":{"Name":"test","Command":"go test"},"OK":true}],"Tried":true,` +
		`"Review":{"summary":"Fine.","findings":[],"Agent":{"Subtype":"success","Turns":3,"CostUSD":0.25}}}],` +
		`"NeedsHuman":false,"Why":""}`)
	c := CostOf(Input{Task: task})
	if c.USD != 2.25 || c.Tokens != nil {
		t.Fatalf("cost = $%v, tokens %+v", c.USD, c.Tokens)
	}
	names := []string{}
	for _, p := range c.Parts {
		names = append(names, p.Part)
		if p.Tokens != nil {
			t.Errorf("part %s has tokens %+v", p.Part, p.Tokens)
		}
	}
	if !slices.Equal(names, []string{ForTask, ForGates, PartReviewer}) {
		t.Errorf("parts = %v", names)
	}

	s := Summarize("", "2026-11-16", []Task{Measure(Input{Task: task}, time.UTC)})
	if s.CostUSD != 2.25 || s.Tokens != nil || *s.MedianCost != 2.25 || s.CostDone != 2.25 {
		t.Errorf("summary = %+v", s)
	}
}

func TestWeeksSayWhatTheTasksDoneCostAgainstTheOnesThatEndedShort(t *testing.T) {
	now := monday.Add(3*24*time.Hour + 9*time.Hour)
	costing := func(id string, state store.State, usd float64, why string) store.Task {
		return seeded(t, id, state, []factory.Round{{Number: 1, Agent: ran(usd, tokens(1)), Gates: passed}}, why)
	}
	done1 := withPR(costing("done1", store.Done, 1, ""))
	done2 := withPR(costing("done2", store.Done, 2, ""))
	done3 := withPR(costing("done3", store.Done, 4, ""))
	stuck := costing("stuck", store.NeedsHuman, 8, "the gates still fail after 2 rounds")
	failed := costing("failed", store.Failed, 3, "")
	cancelled := costing("cancelled", store.Cancelled, 0.5, "")
	notDone := costing("notdone", store.NotDone, 0.125, "")
	running := costing("running", store.Running, 16, "")
	web := withPR(costing("web", store.Done, 0.25, ""))
	web.Source = "/code/web"
	lastWeek := withPR(costing("lastweek", store.Done, 32, ""))
	lastWeek.Created = monday.Add(-2 * 24 * time.Hour)

	var ins []Input
	for _, task := range []store.Task{done1, done2, done3, stuck, failed, cancelled, notDone, running, web, lastWeek} {
		repo := "acme/api"
		if task.Source == "/code/web" {
			repo = "acme/web"
		}
		ins = append(ins, Input{Task: task, Repo: repo})
	}
	rep := Weekly(ins, now, 2, time.UTC)
	if rep.CostNote == "" {
		t.Error("the report does not say its costs are estimates")
	}
	var all, api, webS, before *Summary
	for i, s := range rep.Summaries {
		switch {
		case s.Week == "2026-11-16" && s.Repo == "":
			all = &rep.Summaries[i]
		case s.Week == "2026-11-16" && s.Repo == "acme/api":
			api = &rep.Summaries[i]
		case s.Week == "2026-11-16" && s.Repo == "acme/web":
			webS = &rep.Summaries[i]
		case s.Week == "2026-11-09" && s.Repo == "":
			before = &rep.Summaries[i]
		}
	}
	if all == nil || api == nil || webS == nil || before == nil {
		t.Fatalf("summaries = %+v", rep.Summaries)
	}
	// All that ran this week counts in the total, the running one too; the medians count the ones that ended.
	if all.CostUSD != 34.875 || all.Tokens == nil || *all.Tokens != tokens(9) {
		t.Errorf("total $%v, tokens %+v", all.CostUSD, all.Tokens)
	}
	if all.CostDone != 7.25 || *all.MedianCostDone != 1.5 {
		t.Errorf("done: $%v, median %v", all.CostDone, *all.MedianCostDone)
	}
	if all.CostShort != 11 || *all.MedianCostShort != 5.5 {
		t.Errorf("needs_human or failed: $%v, median %v", all.CostShort, *all.MedianCostShort)
	}
	// Ended: 0.125, 0.25, 0.5, 1, 2, 3, 4, 8. The one not done counts in neither side.
	if *all.MedianCost != 1.5 {
		t.Errorf("median $%v", *all.MedianCost)
	}
	if all.CostParts[ForTask] != 34.875 {
		t.Errorf("parts %v", all.CostParts)
	}
	ids := []string{}
	for _, c := range all.Costliest {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []string{"running", "stuck", "done3", "failed", "done2"}) {
		t.Errorf("costliest = %v", ids)
	}
	if api.CostUSD != 34.625 || api.CostDone != 7 || webS.CostUSD != 0.25 || webS.CostShort != 0 || webS.MedianCostShort != nil {
		t.Errorf("api $%v done $%v; web $%v short $%v", api.CostUSD, api.CostDone, webS.CostUSD, webS.CostShort)
	}
	if before.CostUSD != 32 || len(before.Costliest) != 1 {
		t.Errorf("the week before = $%v, %+v", before.CostUSD, before.Costliest)
	}
}

func ptr[T any](v T) *T { return &v }

func TestTheRunsOfASessionCountWhatEachAddsToIt(t *testing.T) {
	on := func(session string, usd float64) agent.Result {
		return agent.Result{Subtype: "success", SessionID: session, CostUSD: usd, Tokens: tokens(1)}
	}
	trial := func(usd float64) *agent.Result { r := on("e3159ea6", usd); return &r }
	review := func(session string, usd float64, v *factory.Review) *factory.Review {
		c := *v
		c.Agent = on(session, usd)
		return &c
	}
	// The runs of task 25bff784, its agent's all in session e3159ea6, with the total_cost_usd of each.
	r := factory.Report{Rounds: []factory.Round{
		{Number: 1, Agent: on("e3159ea6", 0.63), Gates: passed, Trial: trial(1.12), Review: review("r1", 0.4, blocks)},
		{Number: 2, Agent: on("e3159ea6", 1.23), Gates: passed, Trial: trial(1.44), Review: review("r2", 0.3, blocks)},
		{Number: 3, Agent: on("e3159ea6", 1.55), Gates: passed, Trial: trial(1.74), Review: review("r3", 0.2, approve)},
	}, Learn: trial(1.80)}
	c := costOf(r, []string{ForTask, ForReview, ForReview})
	want := map[string]float64{ForTask: 0.63, ForReview: 0.22, PartTrial: 0.89, PartReviewer: 0.9, PartLearn: 0.06}
	agentAll := 0.0
	for _, p := range c.Parts {
		t.Logf("%-9s %d runs  $%.2f", p.Part, p.Runs, p.USD)
		if p.USD != want[p.Part] {
			t.Errorf("%s costs $%v, want $%v", p.Part, p.USD, want[p.Part])
		}
		if p.Part != PartReviewer {
			agentAll += p.USD
		}
	}
	t.Logf("in all $%.2f: the agent's session $%.2f, the reviewer $%.2f", c.USD, dollars(agentAll), want[PartReviewer])
	if len(c.Parts) != len(want) || dollars(agentAll) != 1.8 || c.USD != 2.7 || *c.Tokens != tokens(10) {
		t.Errorf("cost = %+v", c)
	}
}

func TestATaskCostSaysHowLongItsRunsTook(t *testing.T) {
	took := func(usd float64, d time.Duration) agent.Result {
		r := ran(usd, tokens(1))
		r.Duration = d
		return r
	}
	trial := took(0.5, 90*time.Second)
	review := reviewed(approve, 0.25, tokens(1))
	review.Agent.Duration = 30 * time.Second
	r := factory.Report{Rounds: []factory.Round{
		{Number: 1, Agent: took(1, 4*time.Minute), Gates: broken},
		{Number: 2, Agent: took(1.5, 2*time.Minute+500*time.Millisecond), Gates: passed, Trial: &trial, Review: review},
	}}
	c := costOf(r, []string{ForTask, ForGates})
	if c.Seconds != 240+120+90+30 {
		t.Errorf("the task took %d s", c.Seconds)
	}
	for _, p := range c.Parts {
		want := map[string]int64{ForTask: 240, ForGates: 120, PartTrial: 90, PartReviewer: 30}[p.Part]
		if p.Seconds != want {
			t.Errorf("%s took %d s, want %d", p.Part, p.Seconds, want)
		}
	}
}

func TestReadingsOfThePlansUsageCountApartFromAnyTask(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	rep := Weekly(nil, now, 2, time.UTC)
	rep.Summaries = append(rep.Summaries, Summary{Repo: "acme/api", Week: rep.Weeks[0]})
	AddUsageReads(&rep, []store.UsageRead{{At: now.Add(-time.Hour), USD: 0.0012}, {At: now.Add(-2 * time.Hour)}, {At: now.AddDate(0, 0, -7)}}, time.UTC)
	this, before, repo := rep.Summaries[0], rep.Summaries[1], rep.Summaries[2]
	if this.UsageReads != 2 || this.UsageReadsUSD != 0.0012 || this.CostUSD != 0 {
		t.Errorf("this week = %d readings, $%v, cost_usd %v", this.UsageReads, this.UsageReadsUSD, this.CostUSD)
	}
	if before.UsageReads != 1 {
		t.Errorf("the week before = %d readings", before.UsageReads)
	}
	if repo.UsageReads != 0 {
		t.Errorf("a repository's summary counts %d readings", repo.UsageReads)
	}
}

// What the store keeps of a task that ends is what its report costs here.
func TestTheStoreKeepsWhatATaskCosts(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	session := func(id string, usd float64) agent.Result {
		return agent.Result{SessionID: id, Subtype: "success", CostUSD: usd}
	}
	of := func(id string, usd float64) *agent.Result { r := session(id, usd); return &r }
	report, err := json.Marshal(factory.Report{Plan: &factory.Plan{Agent: session("p", 0.1)}, Rounds: []factory.Round{
		{Number: 1, Agent: session("a", 2), Trial: of("a", 2.4), Review: &factory.Review{Agent: session("r", 0.3), Confirm: of("r", 0.35)}},
		{Number: 2, Agent: session("a", 2.2), Review: &factory.Review{Agent: session("", 0.3)}},
		{Number: 3, Agent: session("a", 3), Trial: of("b", 0.7)}}, Describe: of("a", 3.1), Learn: of("a", 3.3), NoteReview: of("n", 0.05)})
	if err != nil {
		t.Fatal(err)
	}
	task, err := st.Add(store.Task{Source: "a", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(st.Start(task.ID), st.Finish(task.ID, store.Done, report, "")); err != nil {
		t.Fatal(err)
	}
	kept, err := st.Costs([]string{task.ID})
	if want := CostOf(Input{Task: store.Task{Report: report}}).USD; err != nil || want == 0 || kept[task.ID] != want {
		t.Errorf("the store keeps %v, not %v (%v)", kept, want, err)
	}
}
