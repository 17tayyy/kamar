package agent

// Spent is what each of runs, in the order they ran, cost by itself. A run's CostUSD is Claude Code's total_cost_usd, what
// its whole session cost up to it, so a run that went on in a session costs what it adds to the most its session had cost
// before it; the first of its session, or one without a session, costs its CostUSD.
func Spent(runs []*Result) map[*Result]float64 {
	spent := map[*Result]float64{}
	most := map[string]float64{}
	for _, res := range runs {
		if res == nil {
			continue
		}
		usd := res.CostUSD
		if res.SessionID != "" {
			before := most[res.SessionID]
			usd = max(usd-before, 0)
			most[res.SessionID] = max(before, res.CostUSD)
		}
		spent[res] = usd
	}
	return spent
}
