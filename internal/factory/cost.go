package factory

import "github.com/17tayyy/kamar/internal/agent"

// Spent is what each run of r cost by itself, keyed by its address in r. A run's CostUSD is Claude Code's
// total_cost_usd, what its whole session cost up to it, so a run that went on in a session costs what it adds to the
// last run of that session before it; the first of its session, or one without a session, costs its CostUSD.
func Spent(r *Report) map[*agent.Result]float64 {
	spent := map[*agent.Result]float64{}
	last := map[string]float64{}
	add := func(res *agent.Result) {
		if res == nil {
			return
		}
		usd := res.CostUSD
		if res.SessionID != "" && usd > 0 {
			if before, ok := last[res.SessionID]; ok && before <= usd {
				usd -= before
			}
			last[res.SessionID] = res.CostUSD
		}
		spent[res] = usd
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		add(&rd.Agent)
		add(rd.Trial)
		if rd.Review != nil {
			add(&rd.Review.Agent)
		}
	}
	add(r.Learn)
	return spent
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
