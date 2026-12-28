package metrics

import (
	"encoding/json"
	"slices"
	"sort"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// Config is what one of kamar's agents did with one model and effort: its runs, what they cost, the tokens they used,
// apart by kind, and what its runs said, which depends on the agent; and, of the tasks it ran in, how many ended, how
// many were approved at the first round, and their rounds. Model and Effort are empty for the runs of before kamar
// kept them.
type Config struct {
	Agent  string       `json:"agent"`
	Model  string       `json:"model"`
	Effort string       `json:"effort"`
	Runs   int          `json:"runs"`
	USD    float64      `json:"usd"`
	Tokens agent.Tokens `json:"tokens"`
	// Verdicts count what its runs said: a planner's ready, waited or invalid; the agent of a task's done or short,
	// by the task its first round ran in; a trial's tried or not_run; a review's approved, minors, sent_back or
	// no_verdict; learning's learned or nothing; and what came of the notes the reviewer of notes judged.
	Verdicts map[string]int `json:"verdicts"`
	// Tasks are those it ran in, Ended those of them that ended, FirstPass those of these approved at their first
	// round, and Rounds all the rounds of the tasks it ran in.
	Tasks         int      `json:"tasks"`
	Ended         int      `json:"ended"`
	FirstPass     int      `json:"first_pass"`
	FirstPassRate *float64 `json:"first_pass_rate,omitempty"`
	Rounds        int      `json:"rounds"`
	MedianRounds  *float64 `json:"median_rounds,omitempty"`
}

// configKey is an agent with a model and effort.
type configKey struct{ agent, model, effort string }

// ConfigsOf is what each agent did with each model and effort on the tasks created in weeks, as Weekly counts them:
// what they cost adds up to the cost_usd of those weeks. The agents go in the order AgentsOf gives them, and each
// agent's configurations the costliest first.
func ConfigsOf(ins []Input, weeks []string, loc *time.Location) []Config {
	byKey := map[configKey]*Config{}
	tasks := map[configKey]map[string]bool{}
	rounds := map[configKey][]float64{}
	for _, in := range ins {
		if in.Task.State == store.Backlog {
			continue
		}
		m := Measure(in, loc)
		if !slices.Contains(weeks, m.Week) {
			continue
		}
		var r factory.Report
		if len(in.Task.Report) > 0 {
			_ = json.Unmarshal(in.Task.Report, &r)
		}
		spent := factory.Spent(&r)
		ran := func(part string, res *agent.Result) *Config {
			if res == nil || (res.Subtype == "" && res.CostUSD == 0 && res.Tokens.Zero()) {
				return nil
			}
			who := res.Agent
			if who == "" {
				who = part
			}
			k := configKey{who, res.Model, res.Effort}
			c := byKey[k]
			if c == nil {
				c = &Config{Agent: who, Model: res.Model, Effort: res.Effort, Verdicts: map[string]int{}}
				byKey[k], tasks[k] = c, map[string]bool{}
			}
			c.Runs++
			c.USD += spent[res]
			c.Tokens = c.Tokens.Add(res.Tokens)
			if !tasks[k][in.Task.ID] {
				tasks[k][in.Task.ID] = true
				c.Tasks++
				c.Rounds += m.Rounds
				rounds[k] = append(rounds[k], float64(m.Rounds))
				if m.Ended {
					c.Ended++
					if m.FirstPass {
						c.FirstPass++
					}
				}
			}
			return c
		}
		if p := r.Plan; p != nil {
			if c := ran(AgentPlan, &p.Agent); c != nil {
				c.Verdicts[planVerdict(p)]++
			}
		}
		for i := range r.Rounds {
			rd := &r.Rounds[i]
			c := ran(AgentTask, &rd.Agent)
			if i == 0 && c != nil && m.Ended {
				switch in.Task.State {
				case store.Done:
					c.Verdicts["done"]++
				case store.NeedsHuman, store.Failed, store.NotDone:
					c.Verdicts["short"]++
				}
			}
			if c := ran(AgentTrial, rd.Trial); c != nil {
				verdict, _ := trialVerdict(*rd)
				c.Verdicts[verdict]++
			}
			if rd.Review != nil {
				if c := ran(AgentReviewer, &rd.Review.Agent); c != nil {
					verdict, _ := reviewVerdict(rd.Review)
					c.Verdicts[verdict]++
				}
				ran(AgentReviewer, rd.Review.Confirm)
			}
		}
		ran(AgentLearn, r.Describe)
		if c := ran(AgentLearn, r.Learn); c != nil {
			if len(r.Learned) > 0 {
				c.Verdicts["learned"]++
			} else {
				c.Verdicts["nothing"]++
			}
		}
		if c := ran(AgentNotes, r.NoteReview); c != nil {
			for _, n := range in.Learned {
				c.Verdicts[n.Outcome]++
			}
		}
	}
	out := make([]Config, 0, len(byKey))
	for k, c := range byKey {
		c.USD = dollars(c.USD)
		c.FirstPassRate = rate(c.FirstPass, c.Ended)
		if len(rounds[k]) > 0 {
			m := median(rounds[k])
			c.MedianRounds = &m
		}
		out = append(out, *c)
	}
	order := func(name string) int {
		if i := slices.Index(agentOrder, name); i >= 0 {
			return i
		}
		return len(agentOrder)
	}
	sort.Slice(out, func(a, b int) bool {
		x, y := out[a], out[b]
		switch {
		case order(x.Agent) != order(y.Agent):
			return order(x.Agent) < order(y.Agent)
		case x.Agent != y.Agent:
			return x.Agent < y.Agent
		case x.USD != y.USD:
			return x.USD > y.USD
		case x.Model != y.Model:
			return x.Model < y.Model
		}
		return x.Effort < y.Effort
	})
	return out
}
