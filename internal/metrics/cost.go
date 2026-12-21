package metrics

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// The parts of a task's cost that are not the agent's rounds, whose parts are why each round was needed.
const (
	// PartTrial is the agent trying its change end to end.
	PartTrial = "trial"
	// PartReviewer is the reviewer reading the change.
	PartReviewer = "reviewer"
	// PartLearn is the agent saying, at the end, what it learned and, on a public repository, what its pull request
	// says.
	PartLearn = "learn"
	// PartNotes is the reviewer of the notes the agent learned.
	PartNotes = "notes"
	// PartPlan is the planner making the task of its issue, before the first round.
	PartPlan = "plan"
)

// partOrder is the order the parts of a cost are given in.
var partOrder = []string{PartPlan, ForTask, ForGates, ForReview, ForEvidence, ForUnfinished, ForMinors, ForPerson, ForKamar, ForBase, PartTrial, PartReviewer, PartLearn, PartNotes}

// CostNote says what the costs are: with a subscription plan, nobody pays them.
const CostNote = "Costs are estimates: Claude Code's total_cost_usd, what the runs would cost at API prices, each run " +
	"counting what it adds to its session. With a " +
	"subscription plan nobody pays them; they serve to compare tasks, not to bill."

// Cost is what the runs of a task cost, as Claude Code estimates it, the tokens they used and how long they took, in
// all and by part. Tokens is nil when none of its runs kept them, as for the tasks of before kamar did.
type Cost struct {
	USD     float64       `json:"usd"`
	Tokens  *agent.Tokens `json:"tokens,omitempty"`
	Seconds int64         `json:"seconds,omitempty"`
	Parts   []Part        `json:"parts"`
}

// Part is what one part of a task cost: its runs, what they cost, the tokens they used, nil when none kept them, and
// how long they took.
type Part struct {
	Part    string        `json:"part"`
	Runs    int           `json:"runs"`
	USD     float64       `json:"usd"`
	Tokens  *agent.Tokens `json:"tokens,omitempty"`
	Seconds int64         `json:"seconds,omitempty"`
}

// Costly is one of the costliest tasks of a summary.
type Costly struct {
	ID    string  `json:"id"`
	Repo  string  `json:"repo"`
	Task  string  `json:"task"`
	State string  `json:"state"`
	USD   float64 `json:"usd"`
}

// costliest is how many of the costliest tasks a summary names.
const costliest = 5

// CostOf is what a task cost, with each of its rounds' agent counted by why the round was needed.
func CostOf(in Input) Cost {
	return Measure(in, time.UTC).Cost
}

// costOf sums what the runs of a report cost, reasons being why each of its rounds was needed. Each run counts what it
// cost by itself, as factory.Spent says, which also corrects the reports kept before kamar told them apart.
func costOf(r factory.Report, reasons []string) Cost {
	spent := factory.Spent(&r)
	parts := map[string]*Part{}
	add := func(part string, res *agent.Result) {
		if res == nil || (res.Subtype == "" && res.CostUSD == 0 && res.Tokens.Zero()) {
			return
		}
		p := parts[part]
		if p == nil {
			p = &Part{Part: part}
			parts[part] = p
		}
		p.Runs++
		p.USD += spent[res]
		p.Seconds += int64(res.Duration.Seconds())
		if !res.Tokens.Zero() {
			t := res.Tokens
			if p.Tokens != nil {
				t = p.Tokens.Add(t)
			}
			p.Tokens = &t
		}
	}
	if r.Plan != nil {
		add(PartPlan, &r.Plan.Agent)
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		reason := ForTask
		if i < len(reasons) {
			reason = reasons[i]
		}
		add(reason, &rd.Agent)
		add(PartTrial, rd.Trial)
		if rd.Review != nil {
			add(PartReviewer, &rd.Review.Agent)
			add(PartReviewer, rd.Review.Confirm)
		}
	}
	add(PartLearn, r.Describe)
	add(PartLearn, r.Learn)
	add(PartNotes, r.NoteReview)
	c := Cost{Parts: []Part{}}
	for _, name := range partOrder {
		p := parts[name]
		if p == nil {
			continue
		}
		p.USD = dollars(p.USD)
		c.Parts = append(c.Parts, *p)
		c.USD += p.USD
		c.Seconds += p.Seconds
		if p.Tokens != nil {
			t := *p.Tokens
			if c.Tokens != nil {
				t = c.Tokens.Add(t)
			}
			c.Tokens = &t
		}
	}
	c.USD = dollars(c.USD)
	return c
}

// sumCost adds the costs of a summary's tasks to it.
func sumCost(s *Summary, tasks []Task) {
	var all, done, short []float64
	parts := map[string]float64{}
	var tokens agent.Tokens
	for _, t := range tasks {
		s.CostUSD += t.Cost.USD
		if t.Cost.Tokens != nil {
			tokens = tokens.Add(*t.Cost.Tokens)
		}
		for _, p := range t.Cost.Parts {
			parts[p.Part] += p.USD
		}
		if !t.Ended || t.Cost.USD == 0 {
			continue
		}
		all = append(all, t.Cost.USD)
		switch store.State(t.State) {
		case store.Done:
			s.CostDone += t.Cost.USD
			done = append(done, t.Cost.USD)
		case store.NeedsHuman, store.Failed:
			s.CostShort += t.Cost.USD
			short = append(short, t.Cost.USD)
		}
	}
	if !tokens.Zero() {
		s.Tokens = &tokens
	}
	for p, v := range parts {
		parts[p] = dollars(v)
	}
	s.CostParts = parts
	s.CostUSD, s.CostDone, s.CostShort = dollars(s.CostUSD), dollars(s.CostDone), dollars(s.CostShort)
	s.MedianCost, s.MedianCostDone, s.MedianCostShort = medianOf(all), medianOf(done), medianOf(short)
	s.Costliest = []Costly{}
	costly := slices.Clone(tasks)
	sort.SliceStable(costly, func(a, b int) bool { return costly[a].Cost.USD > costly[b].Cost.USD })
	for _, t := range costly {
		if len(s.Costliest) == costliest || t.Cost.USD == 0 {
			break
		}
		s.Costliest = append(s.Costliest, Costly{ID: t.ID, Repo: t.Repo, Task: t.Task, State: t.State, USD: t.Cost.USD})
	}
}

func medianOf(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	m := dollars(median(xs))
	return &m
}

// dollars rounds a sum of costs to a millionth of a dollar, which leaves out what adding floats adds.
func dollars(usd float64) float64 {
	return math.Round(usd*1e6) / 1e6
}
