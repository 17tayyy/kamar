package metrics

import (
	"math"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// as is a run that kept the agent, phase, round, model and effort it ran with.
func as(res agent.Result, who, phase string, round int, model, effort string) agent.Result {
	res.Agent, res.Phase, res.Round, res.Model, res.Effort = who, phase, round, model, effort
	return res
}

func TestWhatEachConfigurationDidAddsUpToTheWeeks(t *testing.T) {
	now := monday.Add(3*24*time.Hour + 9*time.Hour)
	major := &factory.Review{Summary: "breaks", Findings: []factory.Finding{{File: "a.go", Severity: "major", Problem: "nil"}}}
	review := func(rv *factory.Review, round int, effort string) *factory.Review {
		r := reviewed(rv, 0.25, tokens(1))
		r.Agent = as(r.Agent, "reviewer", "review", round, "opus", effort)
		return r
	}
	high := withPR(seeded(t, "high", store.Done, []factory.Round{
		{Number: 1, Agent: as(ran(2, tokens(1)), "task", "implement", 1, "opus", "high"), Gates: passed, Review: review(approve, 1, "max")},
	}, ""))
	medium := withPR(seeded(t, "medium", store.Done, []factory.Round{
		{Number: 1, Agent: as(ran(1, tokens(2)), "task", "implement", 1, "opus", "medium"), Gates: passed, Review: review(major, 1, "max"),
			Trial: func() *agent.Result { r := as(ran(0.5, tokens(1)), "trial", "verify", 1, "sonnet", "low"); return &r }(), Verified: "Verified: opened it"},
		{Number: 2, Agent: as(ran(1.5, tokens(2)), "task", "implement", 2, "opus", "medium"), Gates: passed, Review: review(approve, 2, "max")},
	}, ""))
	short := seeded(t, "short", store.NeedsHuman, []factory.Round{
		{Number: 1, Agent: as(ran(0.75, tokens(3)), "task", "implement", 1, "opus", "medium"), Gates: broken},
	}, "the gates still fail")
	old := seeded(t, "old", store.Done, []factory.Round{{Number: 1, Agent: ran(9, tokens(1)), Gates: passed}}, "")
	ins := []Input{{Task: high, Repo: "acme/api"}, {Task: medium, Repo: "acme/api"}, {Task: short, Repo: "acme/web"}, {Task: old, Repo: "acme/api"}}

	rep := Weekly(ins, now, 1, time.UTC)
	configs := ConfigsOf(ins, rep.Weeks, time.UTC)
	by := map[configKey]Config{}
	sum := 0.0
	var all agent.Tokens
	for _, c := range configs {
		by[configKey{c.Agent, c.Model, c.Effort}] = c
		sum += c.USD
		all = all.Add(c.Tokens)
	}
	if math.Abs(sum-rep.Summaries[0].CostUSD) > 1e-6 || all != *rep.Summaries[0].Tokens {
		t.Errorf("the configurations cost $%v and %+v, the week $%v and %+v", sum, all, rep.Summaries[0].CostUSD, *rep.Summaries[0].Tokens)
	}
	if len(configs) != 5 || configs[0].Agent != "task" || configs[len(configs)-1].Agent != "reviewer" {
		t.Fatalf("configurations = %+v", configs)
	}

	if c := by[configKey{"task", "opus", "high"}]; c.Runs != 1 || c.USD != 2 || c.Tasks != 1 || c.Ended != 1 || c.FirstPass != 1 ||
		*c.FirstPassRate != 1 || c.Rounds != 1 || *c.MedianRounds != 1 || c.Verdicts["done"] != 1 || c.Tokens != tokens(1) {
		t.Errorf("task at high = %+v", c)
	}
	if c := by[configKey{"task", "opus", "medium"}]; c.Runs != 3 || c.USD != 3.25 || c.Tasks != 2 || c.Ended != 2 || c.FirstPass != 0 ||
		*c.FirstPassRate != 0 || c.Rounds != 3 || *c.MedianRounds != 1.5 || c.Verdicts["done"] != 1 || c.Verdicts["short"] != 1 ||
		c.Tokens != (agent.Tokens{Input: 7, Output: 70, CacheWrite: 700, CacheRead: 7000}) {
		t.Errorf("task at medium = %+v", c)
	}
	if c := by[configKey{"reviewer", "opus", "max"}]; c.Runs != 3 || c.USD != 0.75 || c.Tasks != 2 || c.FirstPass != 1 ||
		c.Verdicts["approved"] != 2 || c.Verdicts["sent_back"] != 1 {
		t.Errorf("the reviewer = %+v", c)
	}
	if c := by[configKey{"trial", "sonnet", "low"}]; c.Runs != 1 || c.Verdicts["tried"] != 1 {
		t.Errorf("the trial = %+v", c)
	}
	// A run of before kamar kept its configuration counts as its agent's, with no model nor effort.
	if c := by[configKey{"task", "", ""}]; c.Runs != 1 || c.USD != 9 || c.Verdicts["done"] != 1 {
		t.Errorf("the run of before = %+v", c)
	}
}
