package factory

import "github.com/17tayyy/kamar/internal/agent"

// Spent is what each run of r cost by itself, keyed by its address in r, as agent.Spent says it. A session's cost never
// goes down: one that does is a report of before that added up an agent's going on in implement, and the runs after it
// count only what goes beyond it.
func Spent(r *Report) map[*agent.Result]float64 {
	var runs []*agent.Result
	if r.Plan != nil {
		runs = append(runs, &r.Plan.Agent)
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		runs = append(runs, &rd.Agent, rd.Trial)
		if rd.Review != nil {
			runs = append(runs, &rd.Review.Agent, rd.Review.Confirm)
		}
	}
	return agent.Spent(append(runs, r.Describe, r.Learn, r.NoteReview))
}

// goneOn is res, of a run that went on in prior's session, with what prior took: its turns, tokens, denials and time,
// and what the session cost.
func goneOn(res, prior agent.Result) agent.Result {
	res.Turns, res.CostUSD, res.Denials = res.Turns+prior.Turns, sessionCost(res, prior), res.Denials+prior.Denials
	res.Tokens = res.Tokens.Add(prior.Tokens)
	res.Duration += prior.Duration
	if res.SessionID == "" {
		res.SessionID = prior.SessionID
	}
	return res
}

// sessionCost is what a run that went on in prior's session leaves as its result's cost: total_cost_usd already
// counts prior's, so it is res's own unless res ended without one or in another session.
func sessionCost(res, prior agent.Result) float64 {
	switch {
	case res.SessionID != "" && res.SessionID != prior.SessionID:
		return res.CostUSD + prior.CostUSD
	case res.CostUSD < prior.CostUSD:
		return prior.CostUSD
	}
	return res.CostUSD
}
