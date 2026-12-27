package api

import (
	gocmp "cmp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// performanceLatest is how many of the last works of an agent the performance page names.
const performanceLatest = 5

// workAgents are the agents a work goes through, in its order. That of the summaries of the pull requests is of none.
var workAgents = []string{config.AgentPlan, config.AgentTask, config.AgentTrial, config.AgentReviewer, config.AgentLearn, config.AgentNotes}

// What an agent did, by its counts.
const (
	didRounds    = "rounds"    // the agent of the task: its rounds
	didExtra     = "extra"     // and those after the first
	didReviewed  = "reviewed"  // the reviewer: the rounds it looked at
	didDescribed = "described" // the one that learns: the pull requests it described
	didAsked     = "asked"     // the works it was asked what they learned
	didProposed  = "proposed"  // the notes it proposed
	didNothing   = "nothing"   // the works it had nothing to keep of
	didKept      = "kept"      // the reviewer of the notes: those in the brain
	didDropped   = "dropped"   // those that are not
	didWaiting   = "waiting"   // those nobody has decided on
	didOpen      = "open"      // the summaries: the open pull requests
	didFresh     = "fresh"     // those summed up as they are now
	didOverlap   = "overlap"   // those that touch the same files as another
)

// performanceAgent is what one of kamar's agents did in the works of the week. Works are those that count, and what it
// cost is of all of them, as in the rest of the page: the costs of all the agents add up to the total.
type performanceAgent struct {
	Agent string         `json:"agent"`
	Works int            `json:"works"`
	Did   map[string]int `json:"did"`
	Cost  *float64       `json:"cost_usd,omitempty"`
	// Model and Effort are those it runs with now, whichever it had in the week.
	Model  string `json:"model"`
	Effort string `json:"effort"`
	// Latest are the last works it did something in, with what it did in each.
	Latest []agentWork `json:"latest"`
}

type agentWork struct {
	historyRow
	Did map[string]int `json:"did,omitempty"`
	// Brief is how the summary of a pull request stands, as list_pulls says it.
	Brief string `json:"brief,omitempty"`
	// Mine says that the user opened the pull request.
	Mine bool `json:"mine,omitempty"`
}

// agentsOf are what each agent did in the works of a week. That of the summaries has a row only with now, which says that
// the week is that of today: what kamar keeps of them has no date nor cost.
func (h *historyReads) agentsOf(at int, works []performanceWork, repo string, now bool) ([]performanceAgent, error) {
	var ids []string
	for _, w := range works {
		if w.week == at {
			ids = append(ids, w.task.ID)
		}
	}
	learned, err := h.Store.LearnedIn(ids)
	if err != nil {
		return nil, err
	}
	runs := h.cfg.AgentRuns()
	row := func(name string) performanceAgent {
		run := runs.Run(name)
		return performanceAgent{Agent: name, Did: map[string]int{}, Model: run.Model, Effort: run.Effort, Latest: []agentWork{}}
	}
	out := make([]performanceAgent, len(workAgents))
	for i, name := range workAgents {
		out[i] = row(name)
	}
	for _, w := range works {
		if w.week != at {
			continue
		}
		did, usd := w.agents(learned[w.task.ID])
		for i, name := range workAgents {
			a := &out[i]
			a.Cost = plus(a.Cost, usd[name])
			if len(did[name]) == 0 {
				continue
			}
			lw := agentWork{historyRow: w.row, Did: did[name]}
			if lw.WhyCode == "" {
				// What kamar did not write stays in the work.
				lw.Why = ""
			}
			a.Latest = append(a.Latest, lw)
			if !w.counts() {
				continue
			}
			a.Works++
			for what, n := range did[name] {
				a.Did[what] += n
			}
		}
	}
	for i := range out {
		a := &out[i]
		slices.SortStableFunc(a.Latest, func(x, y agentWork) int { return latestRow(x.historyRow, y.historyRow) })
		a.Latest = slices.Clip(a.Latest[:min(len(a.Latest), performanceLatest)])
	}
	if !now {
		return out, nil
	}
	briefs := row(config.AgentBriefs)
	if err := h.briefed(&briefs, repo); err != nil {
		return nil, err
	}
	return append(out, briefs), nil
}

// agents are what each agent did in a work, none for one that had no part in it, and what each cost.
func (w performanceWork) agents(notes []store.LearnedNote) (map[string]map[string]int, map[string]float64) {
	m := w.measure
	did := map[string]map[string]int{}
	add := func(name, what string, n int) {
		if n == 0 {
			return
		}
		if did[name] == nil {
			did[name] = map[string]int{}
		}
		did[name][what] += n
	}
	usd := map[string]float64{config.AgentPlan: m.PlanUSD, config.AgentLearn: m.LearnUSD, config.AgentNotes: m.NotesUSD}
	if m.Plan != "" {
		add(config.AgentPlan, m.Plan, 1)
	}
	add(config.AgentTask, didRounds, len(m.Rounds))
	add(config.AgentTask, didExtra, max(0, len(m.Rounds)-1))
	for _, rd := range m.Rounds {
		usd[config.AgentTask] += rd.USD
		usd[config.AgentTrial] += rd.TrialUSD
		usd[config.AgentReviewer] += rd.ReviewUSD
		if rd.Trial != "" {
			add(config.AgentTrial, rd.Trial, 1)
		}
		if rd.Review != "" {
			add(config.AgentReviewer, didReviewed, 1)
			add(config.AgentReviewer, rd.Review, 1)
		}
	}
	if m.Described {
		add(config.AgentLearn, didDescribed, 1)
	}
	if m.Learned != nil {
		add(config.AgentLearn, didAsked, 1)
		add(config.AgentLearn, didProposed, *m.Learned)
		if *m.Learned == 0 {
			add(config.AgentLearn, didNothing, 1)
		}
	}
	if m.Reviewed {
		add(config.AgentNotes, didReviewed, 1)
	}
	for _, n := range notes {
		switch n.Outcome {
		case store.NoteKept, store.NoteAccepted:
			add(config.AgentNotes, didKept, 1)
		case store.NoteDropped, store.NoteRejected:
			add(config.AgentNotes, didDropped, 1)
		default:
			add(config.AgentNotes, didWaiting, 1)
		}
	}
	return did, usd
}

// briefed says of the open pull requests in sight how their summaries stand.
func (h *historyReads) briefed(a *performanceAgent, repo string) error {
	open, err := h.Store.EveryOpenPull()
	if err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(p store.Pull) bool {
		project, ours := h.projects[strings.ToLower(p.Repo)]
		return !ours || !h.here(project) || repo != "" && !strings.EqualFold(p.Repo, repo)
	})
	me, err := h.userLogin()
	if err != nil {
		return err
	}
	status, overlaps := h.Tools.Briefs(h.ctx, open), watch.Overlaps(open)
	for _, p := range open {
		key := pullKeyOf(p.Repo, p.Pull.Number)
		a.Did[didOpen]++
		if status[key] == "fresh" {
			a.Did[didFresh]++
		}
		if len(overlaps[key]) > 0 {
			a.Did[didOverlap]++
		}
		r := h.pullRow(p, h.projects[strings.ToLower(p.Repo)])
		// It has not ended, and one of kamar's own says so by its task.
		r.Kind, r.Task = "", p.TaskID
		a.Latest = append(a.Latest, agentWork{historyRow: r, Brief: status[key], Mine: me != "" && strings.EqualFold(p.Pull.Author, me)})
	}
	slices.SortStableFunc(a.Latest, func(x, y agentWork) int {
		return gocmp.Or(boolOrder(x.Brief != "fresh")-boolOrder(y.Brief != "fresh"), latestRow(x.historyRow, y.historyRow))
	})
	a.Latest = slices.Clip(a.Latest[:min(len(a.Latest), performanceLatest)])
	return nil
}
