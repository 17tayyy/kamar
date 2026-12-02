package metrics

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// The agents a task goes through, each with its part of the task's cost: the planner, the agent of the task, whose
// part are all its rounds, its trial end to end, the reviewer, the run that says what the task learned, and the
// reviewer of the notes.
const (
	AgentPlan     = PartPlan
	AgentTask     = "task"
	AgentTrial    = PartTrial
	AgentReviewer = PartReviewer
	AgentLearn    = PartLearn
	AgentNotes    = PartNotes
)

var agentOrder = []string{AgentPlan, AgentTask, AgentTrial, AgentReviewer, AgentLearn, AgentNotes}

// latest is how many of its latest results an agent lists.
const latest = 5

// Agent is what one of kamar's agents did on the tasks of a week: what it cost, its runs, the tasks it worked on, what
// it counts, which depends on the agent, the repositories it worked in and its latest results, the latest first.
type Agent struct {
	Agent  string         `json:"agent"`
	USD    float64        `json:"usd"`
	Runs   int            `json:"runs"`
	Tasks  int            `json:"tasks"`
	Counts map[string]int `json:"counts"`
	Repos  []string       `json:"repos"`
	Latest []Outcome      `json:"latest"`
}

// Outcome is one result of an agent on a task: its verdict, which depends on the agent, the round, a number, such as
// the findings of a review, and what it said.
type Outcome struct {
	ID      string    `json:"id"`
	Task    string    `json:"task"`
	Repo    string    `json:"repo"`
	At      time.Time `json:"at"`
	Verdict string    `json:"verdict"`
	Round   int       `json:"round,omitempty"`
	N       int       `json:"n,omitempty"`
	Text    string    `json:"text,omitempty"`
}

// agentOf is the agent a part of a task's cost is of: every round of the agent of the task, whatever it was for, is
// its own.
func agentOf(part string) string {
	switch part {
	case PartPlan, PartTrial, PartReviewer, PartLearn, PartNotes:
		return part
	}
	return AgentTask
}

// AgentsOf is what each of kamar's agents did on the tasks created in the week of week, as Weekly counts them: what
// each cost adds up to the week's cost_usd.
func AgentsOf(ins []Input, week string, loc *time.Location) []Agent {
	byName := map[string]*Agent{}
	repos := map[string]map[string]bool{}
	tasks := map[string]map[string]bool{}
	for _, name := range agentOrder {
		byName[name] = &Agent{Agent: name, Counts: map[string]int{}, Repos: []string{}, Latest: []Outcome{}}
		repos[name], tasks[name] = map[string]bool{}, map[string]bool{}
	}
	worked := func(name string, in Input) {
		repos[name][in.Repo] = true
		tasks[name][in.Task.ID] = true
	}
	for _, in := range ins {
		if in.Task.State == store.Backlog {
			continue
		}
		m := Measure(in, loc)
		if m.Week != week {
			continue
		}
		t := in.Task
		var r factory.Report
		if len(t.Report) > 0 {
			_ = json.Unmarshal(t.Report, &r)
		}
		for _, p := range m.Cost.Parts {
			a := byName[agentOf(p.Part)]
			a.USD += p.USD
			a.Runs += p.Runs
		}
		at := t.Finished
		if at.IsZero() || t.State == store.Running {
			at = t.Started
		}
		if at.IsZero() {
			at = t.Created
		}
		out := func(name, verdict string, round, n int, text string) {
			a := byName[name]
			a.Latest = append(a.Latest, Outcome{ID: t.ID, Task: m.Task, Repo: in.Repo, At: at, Verdict: verdict, Round: round, N: n,
				Text: strings.TrimSpace(firstLine(text))})
		}

		if p := r.Plan; p != nil {
			a := byName[AgentPlan]
			worked(AgentPlan, in)
			verdict := planVerdict(p)
			a.Counts[verdict]++
			said := p.Invalid
			if said == "" && len(p.Questions) > 0 {
				said = p.Questions[0]
			}
			out(AgentPlan, verdict, 0, len(p.Questions), said)
		}

		if len(r.Rounds) > 0 {
			a := byName[AgentTask]
			worked(AgentTask, in)
			a.Counts["rounds"] += len(r.Rounds)
			a.Counts["extra"] += len(r.Rounds) - 1
			switch t.State {
			case store.Done:
				a.Counts["done"]++
			case store.NeedsHuman, store.Failed, store.NotDone:
				a.Counts["short"]++
			}
			why := ""
			if t.State != store.Done {
				why = m.Why
			}
			out(AgentTask, string(t.State), 0, len(r.Rounds), why)
		}

		for _, rd := range r.Rounds {
			if rd.Tried || rd.Trial != nil {
				a := byName[AgentTrial]
				worked(AgentTrial, in)
				a.Counts["tried"]++
				verdict, said := trialVerdict(rd)
				if verdict == "not_run" {
					a.Counts["not_run"]++
				}
				out(AgentTrial, verdict, rd.Number, len(rd.Evidence), said)
			}
			if v := rd.Review; v != nil {
				a := byName[AgentReviewer]
				worked(AgentReviewer, in)
				a.Counts["reviewed"]++
				verdict, said := reviewVerdict(v)
				a.Counts[verdict]++
				out(AgentReviewer, verdict, rd.Number, len(v.Findings), said)
			}
		}

		if r.Learn != nil || r.Describe != nil {
			a := byName[AgentLearn]
			worked(AgentLearn, in)
			a.Counts["proposed"] += len(r.Learned)
			names := make([]string, 0, len(r.Learned))
			for _, l := range r.Learned {
				names = append(names, l.Name)
			}
			verdict := "learned"
			if len(r.Learned) == 0 {
				verdict = "nothing"
			}
			out(AgentLearn, verdict, 0, len(r.Learned), strings.Join(names, ", "))
		}

		if r.NoteReview != nil || len(in.Learned) > 0 {
			a := byName[AgentNotes]
			worked(AgentNotes, in)
			for _, n := range in.Learned {
				a.Counts[n.Outcome]++
				if n.Outcome == store.NoteKept && !n.Stale.IsZero() {
					a.Counts["stale"]++
				}
				when := n.At
				if when.IsZero() {
					when = at
				}
				said := n.Reason
				if n.Why != "" {
					said = strings.TrimSpace(strings.TrimSpace(said + " " + n.Why))
				}
				a.Latest = append(a.Latest, Outcome{ID: t.ID, Task: n.Name, Repo: in.Repo, At: when, Verdict: n.Outcome,
					Text: strings.TrimSpace(firstLine(said))})
			}
		}
	}
	out := make([]Agent, 0, len(agentOrder))
	for _, name := range agentOrder {
		a := byName[name]
		a.USD = dollars(a.USD)
		a.Tasks = len(tasks[name])
		for r := range repos[name] {
			if r != "" {
				a.Repos = append(a.Repos, r)
			}
		}
		sort.Strings(a.Repos)
		sort.SliceStable(a.Latest, func(x, y int) bool {
			if !a.Latest[x].At.Equal(a.Latest[y].At) {
				return a.Latest[x].At.After(a.Latest[y].At)
			}
			return a.Latest[x].Round > a.Latest[y].Round
		})
		a.Latest = slices.Clip(a.Latest[:min(len(a.Latest), latest)])
		out = append(out, *a)
	}
	return out
}

// planVerdict is what a planner made of its issue: ready, waited or invalid.
func planVerdict(p *factory.Plan) string {
	switch {
	case p.Invalid != "":
		return "invalid"
	case p.Waited || (!p.Ready() && len(p.Questions) > 0):
		return PlanWaited
	case p.Ready():
		return PlanReady
	}
	return "invalid"
}

// trialVerdict is whether the agent tried a round's change end to end, tried or not_run, and what it said of it.
func trialVerdict(rd factory.Round) (verdict, said string) {
	said = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rd.Verified), "Verified:"))
	if said == "" || strings.HasPrefix(strings.ToLower(said), "not run") {
		return "not_run", said
	}
	return "tried", said
}

// reviewVerdict is what a review said of its change, approved, minors, sent_back or no_verdict, and its summary.
func reviewVerdict(v *factory.Review) (verdict, said string) {
	switch {
	case v.Invalid != "" || v.Tampered:
		said = v.Summary
		if v.Invalid != "" {
			said = v.Invalid
		}
		return "no_verdict", said
	case !v.Approved():
		return "sent_back", v.Summary
	case len(v.Findings) > 0:
		return "minors", v.Summary
	}
	return "approved", v.Summary
}
