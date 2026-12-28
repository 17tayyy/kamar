// Package metrics measures how far kamar's work goes without a person: the rounds each task took and why, the times
// a person stepped in, how it ended, how long it took and what it cost, and the same by repository and week.
package metrics

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// Why each round was needed.
const (
	// ForTask is the first round, at the task itself.
	ForTask = "task"
	// ForGates is a round that fixes the gates the round before broke.
	ForGates = "gates"
	// ForReview is a round that fixes the blocker or major findings of the reviewer.
	ForReview = "review"
	// ForMinors is the round at the minor findings of a review that approved the change.
	ForMinors = "minors"
	// ForPerson is a round a person started, by answering the agent or telling it how to go on.
	ForPerson = "person"
	// ForKamar is a round kamar started on its own after the task ended, as for a failing CI.
	ForKamar = "kamar"
	// ForBase is a round kamar started on its own after the task ended to bring its pull request up to date with a base
	// it conflicts with.
	ForBase = "base"
	// ForEvidence is a round that gives what the round before's evidence map or work map lacked, which kamar sent back
	// before a review.
	ForEvidence = "evidence"
	// ForUnfinished is a round that finishes what the agent's run before left when it stopped short.
	ForUnfinished = "unfinished"
)

// Input is a task as the store has it, with the repository it is on, every time it went on, how many times the user
// said something to its agent while it worked, and when its pull request merged, zero when it did not or kamar does
// not know, and whether kamar merged it by itself.
type Input struct {
	Task        store.Task
	Repo        string
	Replies     []store.Reply
	Messages    int
	Merged      time.Time
	MergedAlone bool
	// Learned is what came of the notes it learned for the user's brain.
	Learned []store.LearnedNote
	// After is what mended its pull request in the days after it merged, once they passed.
	After []store.AfterMerge
}

// Interventions count the times a person stepped in on a task: answering its agent's question, telling it something
// after it finished, having it go on after it was cut short or failed, and telling it something while it worked.
// Kamar is the times kamar had it go on on its own, which are not a person's.
type Interventions struct {
	Answered int `json:"answered"`
	After    int `json:"after_end"`
	Resumed  int `json:"after_stop"`
	Said     int `json:"while_working"`
	Total    int `json:"total"`
	Kamar    int `json:"by_kamar,omitempty"`
}

func (i *Interventions) add(o Interventions) {
	i.Answered += o.Answered
	i.After += o.After
	i.Resumed += o.Resumed
	i.Said += o.Said
	i.Total += o.Total
	i.Kamar += o.Kamar
}

// Task is what one task measures.
type Task struct {
	ID      string    `json:"id"`
	Repo    string    `json:"repo"`
	Task    string    `json:"task"`
	Created time.Time `json:"created"`
	Week    string    `json:"week"`
	State   string    `json:"state"`
	// Why is why it ended as it did, when it did not end done, or what went wrong after, such as publishing.
	Why string `json:"why,omitempty"`
	// WhyCode is what Why counts as among the summary's whys, of a task that ended short.
	WhyCode string `json:"why_code,omitempty"`
	// Ended says it is not in the backlog, queued, running or waiting for an answer: the rates count only the tasks
	// that ended. One that waits is not done yet, and would leave the rates the moment a person answers it.
	Ended   bool     `json:"ended"`
	Rounds  int      `json:"rounds"`
	Reasons []string `json:"round_reasons"`
	// FirstPass says its first round's change was approved: its gates passed and the reviewer, if any, approved.
	FirstPass bool `json:"first_pass"`
	// Autonomous says it ended done with its pull request, when it wanted one, without a person stepping in.
	Autonomous    bool          `json:"autonomous"`
	PR            string        `json:"pr,omitempty"`
	Interventions Interventions `json:"interventions"`
	// Queued, Worked and ToMerge are seconds: from created to its first start, at work in its runs, and from when it
	// last ended to when its pull request merged.
	Queued  *int64 `json:"queued_seconds,omitempty"`
	Worked  *int64 `json:"worked_seconds,omitempty"`
	ToMerge *int64 `json:"to_merge_seconds,omitempty"`
	// MergedAlone says kamar merged its pull request by itself, with no person asking.
	MergedAlone bool `json:"merged_alone,omitempty"`
	// AfterMerge is what mended its pull request in the days after it merged, once they passed.
	AfterMerge []store.AfterMerge `json:"after_merge,omitempty"`
	// NotesKept are the notes it learned that kamar kept in the brain on its own, and NotesStale those of them a later
	// check of the brain found out of date.
	NotesKept  int `json:"notes_kept,omitempty"`
	NotesStale int `json:"notes_stale,omitempty"`
	// Cost is what its runs cost, an estimate, in all and by part.
	Cost Cost `json:"cost"`
	// Plan is what its planner made of its issue: PlanReady when it made the task at once, PlanWaited when the task
	// waited for the user first; empty without a planner.
	Plan string `json:"plan,omitempty"`
	// Received are the notes of the brain its agent was given, by path: in the block its prompt began with and from
	// the hook on files.
	Received []string `json:"notes_received,omitempty"`
}

// What a task's planner made of its issue.
const (
	PlanReady  = "ready"
	PlanWaited = "waited"
)

// Mended is how many of some pull requests were mended in the Days after they merged: Fixed by later fixes that changed
// lines they wrote, Fixes in all, and Reverted.
type Mended struct {
	Days      int      `json:"days"`
	Pulls     int      `json:"pulls"`
	Fixed     int      `json:"fixed"`
	FixedRate *float64 `json:"fixed_rate"`
	Fixes     int      `json:"fixes"`
	Reverted  int      `json:"reverted"`
}

// Why is how many tasks ended in a state for one reason: Why is its text as Reason has it, and Code its code, or that
// text when kamar did not write it.
type Why struct {
	State string `json:"state"`
	Code  string `json:"code"`
	Why   string `json:"why"`
	N     int    `json:"n"`
}

// Summary is what the tasks created in a week on a repository, or on all of them when Repo is empty, measure.
type Summary struct {
	Repo  string `json:"repo,omitempty"`
	Week  string `json:"week"`
	Tasks int    `json:"tasks"`
	Ended int    `json:"ended"`
	// Autonomous are the tasks that ended done with their pull request without a person stepping in, the main figure,
	// and AutonomousRate their part of the ones that ended.
	Autonomous     int      `json:"autonomous"`
	AutonomousRate *float64 `json:"autonomous_rate,omitempty"`
	FirstPass      int      `json:"first_pass"`
	FirstPassRate  *float64 `json:"first_pass_rate,omitempty"`
	MedianRounds   *float64 `json:"median_rounds,omitempty"`
	// Rounds is how many rounds there were for each reason.
	Rounds        map[string]int `json:"round_reasons"`
	Done          int            `json:"done"`
	NeedsHuman    int            `json:"needs_human"`
	Failed        int            `json:"failed"`
	Cancelled     int            `json:"cancelled"`
	Waiting       int            `json:"waiting"`
	NotDone       int            `json:"not_done"`
	Whys          []Why          `json:"whys"`
	Interventions Interventions  `json:"interventions"`
	// Intervened are the tasks a person stepped in on at least once.
	Intervened int `json:"intervened"`
	Merged     int `json:"merged"`
	// MergedAlone are the pull requests kamar merged by itself, with no person asking.
	MergedAlone int `json:"merged_alone"`
	// AfterMerge is what mended the pull requests whose days after their merge ended in the week, by the days measured,
	// whenever their tasks were created.
	AfterMerge []Mended `json:"after_merge,omitempty"`
	// NotesKept are the notes its tasks learned that kamar kept in the brain on its own, and NotesStale those of them a
	// later check of the brain found out of date.
	NotesKept    int    `json:"notes_kept"`
	NotesStale   int    `json:"notes_stale"`
	MedianMerge  *int64 `json:"median_to_merge_seconds,omitempty"`
	MedianQueued *int64 `json:"median_queued_seconds,omitempty"`
	MedianWorked *int64 `json:"median_worked_seconds,omitempty"`
	// CostUSD is what the runs of its tasks cost, an estimate, with the tokens they used when they kept them and what
	// each part cost. The medians and CostDone and CostShort count the tasks that ended: done, and needs_human or
	// failed.
	CostUSD         float64            `json:"cost_usd"`
	Tokens          *agent.Tokens      `json:"tokens,omitempty"`
	CostParts       map[string]float64 `json:"cost_parts"`
	MedianCost      *float64           `json:"median_cost_usd,omitempty"`
	CostDone        float64            `json:"cost_done_usd"`
	MedianCostDone  *float64           `json:"median_cost_done_usd,omitempty"`
	CostShort       float64            `json:"cost_short_usd"`
	MedianCostShort *float64           `json:"median_cost_short_usd,omitempty"`
	// Costliest are its costliest tasks, the costliest first.
	Costliest []Costly `json:"costliest"`
	// PlannedReady are the tasks whose planner found their issue ready, PlannedAlone those of them that ended done
	// without a person stepping in, and PlannedWaited those that waited for the user before an agent started.
	PlannedReady  int `json:"planned_ready"`
	PlannedAlone  int `json:"planned_alone"`
	PlannedWaited int `json:"planned_waited"`
	// UsageReads are the times kamar read the plan's usage while the queue waited for it, and UsageReadsUSD what they
	// cost: the plan's, apart from any task and so from cost_usd. Only the summaries of all repositories count them.
	UsageReads    int     `json:"usage_reads,omitempty"`
	UsageReadsUSD float64 `json:"usage_reads_usd,omitempty"`
}

// Report is the weeks measured, the latest first, the summaries of each, of all repositories first and then of each,
// the tasks they count and, when asked, what each agent did in the latest week.
type Report struct {
	Now       time.Time `json:"now"`
	CostNote  string    `json:"cost_note"`
	Weeks     []string  `json:"weeks"`
	Summaries []Summary `json:"summaries"`
	Tasks     []Task    `json:"tasks,omitempty"`
	Agents    []Agent   `json:"agents,omitempty"`
	// Configs are, when asked, what each agent did with each model and effort over the weeks measured.
	Configs []Config `json:"configs,omitempty"`
	// Brain is how the notes of each shelf of the brain served the tasks and the user's sessions, when asked.
	Brain []ShelfUse `json:"brain,omitempty"`
}

// Lean is a task's report without the long texts that no measure reads: what its runs said, the output of its gates and
// its diff. Whoever measures many tasks keeps these, not the whole reports, which may be megabytes each. A report that
// is not one stays as it is.
func Lean(report json.RawMessage) json.RawMessage {
	var r factory.Report
	if len(report) == 0 || json.Unmarshal(report, &r) != nil {
		return report
	}
	quiet := func(runs ...*agent.Result) {
		for _, run := range runs {
			if run != nil {
				run.Text, run.Structured = "", nil
			}
		}
	}
	quiet(r.Learn, r.Describe, r.NoteReview)
	if r.Plan != nil {
		quiet(&r.Plan.Agent)
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		quiet(&rd.Agent, rd.Trial)
		rd.Log, rd.Changes = "", nil
		for k := range rd.Gates {
			rd.Gates[k].Output = ""
		}
		if rd.Review != nil {
			quiet(&rd.Review.Agent)
			rd.Review.Log = ""
		}
	}
	r.Log, r.Changes, r.Setup, r.DiffStat, r.Description, r.PRText = nil, nil, nil, "", "", ""
	lean, err := json.Marshal(r)
	if err != nil {
		return report
	}
	return lean
}

// paired is which reply the store kept had a task go on in each of its told rounds, by their index.
type paired struct {
	// byKamar are the rounds kamar had it go on in, and before those told before the store kept who did.
	byKamar map[int]bool
	// afterCut are the replies, by theirs, that had it go on in the round after one its computer cut.
	afterCut map[int]bool
	before   []int
}

// ByKamar are the rounds, by their index, that kamar and not the user had a task go on in, as the replies the store kept
// of it say.
func ByKamar(rounds []factory.Round, replies []store.Reply) map[int]bool {
	return pair(rounds, replies).byKamar
}

func pair(rounds []factory.Round, replies []store.Reply) paired {
	told := []int{}
	for i, rd := range rounds {
		if rd.Told != "" && i > 0 {
			told = append(told, i)
		}
	}
	byKamar := map[int]bool{}
	// afterCut are the replies the store recorded that had the task go on in the round after one its computer cut.
	afterCut := map[int]bool{}
	// A reply the store kept with its round goes with that round, which the last of them told: one that a run cut
	// before it started, or that only wrote its pull request, never heard, is told no round, and the next goes to the
	// same. One its round did not hear went to the round before, when that told round heard no other: the round
	// before it, which Claude Code could not run as it was missing or signed out, is dropped when the task goes on. The
	// others, kept before it knew their round, go with the told rounds those leave, in order.
	isTold := func(i int) bool { return i > 0 && i < len(rounds) && rounds[i].Told != "" }
	heard := map[int]bool{}
	last := map[int]int{}
	var older []int
	for k, rp := range replies {
		if rp.Round < 1 {
			older = append(older, k)
		} else if isTold(rp.Round - 1) {
			last[rp.Round-1] = k
		}
	}
	for i, k := range last {
		byKamar[i], heard[i] = replies[k].By == store.ByKamar, true
	}
	for k, rp := range replies {
		if rp.Round < 1 {
			continue
		}
		i := rp.Round - 1
		if j, ok := last[i]; (!ok || j != k) && isTold(i-1) && !heard[i-1] {
			i--
			byKamar[i], heard[i] = rp.By == store.ByKamar, true
		}
		if i > 0 && i <= len(rounds) {
			afterCut[k] = rounds[i-1].Cut
		}
	}
	told = slices.DeleteFunc(told, func(i int) bool { return heard[i] })
	// The replies the store recorded are the last ones; the rounds told before it recorded them say what they can.
	legacy := max(len(told)-len(older), 0)
	for k, i := range told {
		if k < legacy {
			byKamar[i] = reason.Tells(rounds[i].Told, reason.CIFailed) || reason.Tells(rounds[i].Told, reason.BaseConflicts)
			continue
		}
		byKamar[i] = replies[older[k-legacy]].By == store.ByKamar
		afterCut[older[k-legacy]] = rounds[i-1].Cut
	}
	return paired{byKamar, afterCut, told[:min(legacy, len(told))]}
}

// Measure measures one task, with its week in loc.
func Measure(in Input, loc *time.Location) Task {
	t := in.Task
	m := Task{ID: t.ID, Repo: in.Repo, Task: firstLine(t.Text), Created: t.Created, Week: WeekOf(t.Created, loc).Format(time.DateOnly),
		State: string(t.State), PR: t.PRURL}
	m.Ended = !slices.Contains([]store.State{store.Backlog, store.Queued, store.Running, store.Waiting}, t.State)
	var r factory.Report
	if len(t.Report) > 0 {
		_ = json.Unmarshal(t.Report, &r)
	}
	m.Rounds = len(r.Rounds)
	m.Reasons = []string{}

	who := pair(r.Rounds, in.Replies)
	byKamar, afterCut := who.byKamar, who.afterCut
	for _, i := range who.before {
		rd, before := r.Rounds[i], r.Rounds[i-1]
		switch {
		case byKamar[i]:
			m.Interventions.Kamar++
		case before.Asked != "" || reason.Tells(rd.Told, reason.SecretStored):
			m.Interventions.Answered++
		case before.Cut:
			m.Interventions.Resumed++
		default:
			m.Interventions.After++
		}
	}
	for k, rp := range in.Replies {
		switch {
		case rp.By == store.ByKamar:
			m.Interventions.Kamar++
		case rp.After == store.Waiting:
			m.Interventions.Answered++
		case rp.After == store.Failed || rp.After == store.Cancelled || rp.After == store.NeedsHuman && afterCut[k]:
			// A task kamar could not have go on after its computer cut it waits for a person.
			m.Interventions.Resumed++
		default:
			m.Interventions.After++
		}
	}
	m.Interventions.Said = in.Messages
	m.Interventions.Total = m.Interventions.Answered + m.Interventions.After + m.Interventions.Resumed + m.Interventions.Said

	for i := range r.Rounds {
		m.Reasons = append(m.Reasons, reasonOf(r.Rounds, i, byKamar[i]))
	}
	if len(r.Rounds) > 0 {
		m.FirstPass = approved(r.Rounds[0], len(r.Rounds) == 1 && t.State == store.Done)
	}
	switch t.State {
	case store.Done:
		m.Why = t.Error
	case store.NeedsHuman, store.NotDone:
		m.Why = r.Why
		if m.Why == "" {
			m.Why = t.Error
		}
	case store.Waiting:
		m.Why = r.Question
	default:
		m.Why = t.Error
	}
	switch t.State {
	case store.NeedsHuman, store.Failed, store.NotDone:
		m.WhyCode = codeOf(m.Why)
	}
	m.Autonomous = t.State == store.Done && (t.PRURL != "" || !t.WantsPR) && m.Interventions.Total == 0

	start := t.FirstStarted
	if start.IsZero() {
		start = t.Started
	}
	if !start.IsZero() && !t.Created.IsZero() {
		m.Queued = seconds(start.Sub(t.Created))
	}
	switch {
	case t.Worked > 0:
		m.Worked = seconds(t.Worked)
	case m.Ended && !t.Started.IsZero() && t.Finished.After(t.Started):
		// A task that ended before kamar kept its time at work: its last run is what it knows.
		m.Worked = seconds(t.Finished.Sub(t.Started))
	}
	if !in.Merged.IsZero() && !t.Finished.IsZero() {
		m.ToMerge = seconds(in.Merged.Sub(t.Finished))
	}
	m.MergedAlone, m.AfterMerge = in.MergedAlone, in.After
	for _, n := range in.Learned {
		if n.Outcome == store.NoteKept {
			m.NotesKept++
			if !n.Stale.IsZero() {
				m.NotesStale++
			}
		}
	}
	m.Received = r.Received.All()
	m.Cost = costOf(r, m.Reasons)
	switch {
	case r.Plan == nil:
	case r.Plan.Waited:
		m.Plan = PlanWaited
	case r.Plan.Ready():
		m.Plan = PlanReady
	}
	return m
}

// reasonOf is why the round i of rounds was needed.
func reasonOf(rounds []factory.Round, i int, byKamar bool) string {
	rd := rounds[i]
	switch {
	case i == 0:
		return ForTask
	case rd.Told != "" && byKamar && reason.Tells(rd.Told, reason.BaseConflicts):
		return ForBase
	case rd.Told != "" && byKamar:
		return ForKamar
	case rd.Told != "":
		return ForPerson
	case rd.Minors:
		return ForMinors
	}
	before := rounds[i-1]
	switch {
	case len(before.Gates) > 0 && !gates.Passed(before.Gates):
		return ForGates
	case len(before.Unproven) > 0 || len(before.Undone) > 0:
		return ForEvidence
	case before.Review != nil && !before.Review.Approved():
		return ForReview
	}
	return ForUnfinished
}

// approved says a round's change was approved: the reviewer approved it or, without one, its gates passed. A round
// with neither was approved when the task ended done with it.
func approved(rd factory.Round, doneWithIt bool) bool {
	switch {
	case rd.Cut || rd.Asked != "" || rd.Unread || rd.Agent.IsError || len(rd.Unproven) > 0 || len(rd.Undone) > 0:
		return false
	case rd.Review != nil:
		return gates.Passed(rd.Gates) && rd.Review.Approved()
	case len(rd.Gates) > 0:
		return gates.Passed(rd.Gates)
	}
	return doneWithIt
}

// WeekOf is the Monday, at its start in loc, of the week t falls in.
func WeekOf(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	d := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-d, 0, 0, 0, 0, loc)
}

// Weekly measures every task created in the weeks from the one now falls in back to weeks of them, but those of the
// backlog, and sums them by week, for all the repositories and for each.
func Weekly(ins []Input, now time.Time, weeks int, loc *time.Location) Report {
	weeks = max(weeks, 1)
	this := WeekOf(now, loc)
	rep := Report{Now: now, CostNote: CostNote, Weeks: []string{}, Summaries: []Summary{}, Tasks: []Task{}}
	in := map[string]bool{}
	for i := range weeks {
		w := this.AddDate(0, 0, -7*i).Format(time.DateOnly)
		rep.Weeks = append(rep.Weeks, w)
		in[w] = true
	}
	byWeek := map[string][]Task{}
	repos := map[string]bool{}
	for _, i := range ins {
		if i.Task.State == store.Backlog {
			// Nobody started it yet: there is nothing of kamar's to measure.
			continue
		}
		m := Measure(i, loc)
		if !in[m.Week] {
			continue
		}
		rep.Tasks = append(rep.Tasks, m)
		byWeek[m.Week] = append(byWeek[m.Week], m)
		repos[m.Repo] = true
	}
	sort.SliceStable(rep.Tasks, func(a, b int) bool { return rep.Tasks[a].Created.After(rep.Tasks[b].Created) })
	names := make([]string, 0, len(repos))
	for r := range repos {
		names = append(names, r)
	}
	sort.Strings(names)
	for _, w := range rep.Weeks {
		ts := byWeek[w]
		rep.Summaries = append(rep.Summaries, Summarize("", w, ts))
		for _, r := range names {
			var of []Task
			for _, t := range ts {
				if t.Repo == r {
					of = append(of, t)
				}
			}
			if len(of) > 0 {
				rep.Summaries = append(rep.Summaries, Summarize(r, w, of))
			}
		}
	}
	return rep
}

// AddUsageReads counts the readings of the plan's usage in the summaries of all repositories of their week.
func AddUsageReads(rep *Report, reads []store.UsageRead, loc *time.Location) {
	for _, r := range reads {
		week := WeekOf(r.At, loc).Format(time.DateOnly)
		for i := range rep.Summaries {
			if s := &rep.Summaries[i]; s.Repo == "" && s.Week == week {
				s.UsageReads++
				s.UsageReadsUSD = dollars(s.UsageReadsUSD + r.USD)
			}
		}
	}
}

// Merge is a pull request of a task on a repository, when it merged and what mended it since.
type Merge struct {
	Repo  string
	At    time.Time
	After []store.AfterMerge
}

// AddAfterMerge counts what mended the merged pull requests, whenever their tasks were created: each measure in the
// summaries of the week its days after the merge ended, for all the repositories and for the pull request's.
func AddAfterMerge(rep *Report, merges []Merge, loc *time.Location) {
	for _, m := range merges {
		for _, a := range m.After {
			week := WeekOf(m.At.AddDate(0, 0, a.Days), loc).Format(time.DateOnly)
			if a.Unmeasured || !slices.Contains(rep.Weeks, week) {
				continue
			}
			rep.summary("", week).mended(a)
			rep.summary(m.Repo, week).mended(a)
		}
	}
}

// summary is the summary of a week of the report on a repository, which it adds in its place when no task of that week
// was on it.
func (rep *Report) summary(repo, week string) *Summary {
	i, ok := slices.BinarySearchFunc(rep.Summaries, repo, func(s Summary, repo string) int {
		// The weeks go from the latest back.
		return cmp.Or(strings.Compare(week, s.Week), strings.Compare(s.Repo, repo))
	})
	if !ok {
		rep.Summaries = slices.Insert(rep.Summaries, i, Summarize(repo, week, nil))
	}
	return &rep.Summaries[i]
}

// Summarize sums the tasks of a week on a repository.
func Summarize(repo, week string, tasks []Task) Summary {
	s := Summary{Repo: repo, Week: week, Tasks: len(tasks), Rounds: map[string]int{}, Whys: []Why{}}
	var rounds []float64
	var merge, queued, worked []int64
	whys := map[Why]int{}
	for _, t := range tasks {
		for _, r := range t.Reasons {
			s.Rounds[r]++
		}
		s.Interventions.add(t.Interventions)
		if t.Interventions.Total > 0 {
			s.Intervened++
		}
		if t.Queued != nil {
			queued = append(queued, *t.Queued)
		}
		if t.ToMerge != nil {
			s.Merged++
			merge = append(merge, *t.ToMerge)
		}
		if t.MergedAlone {
			s.MergedAlone++
		}
		s.NotesKept += t.NotesKept
		s.NotesStale += t.NotesStale
		switch t.Plan {
		case PlanReady:
			s.PlannedReady++
			if t.Autonomous {
				s.PlannedAlone++
			}
		case PlanWaited:
			s.PlannedWaited++
		}
		if store.State(t.State) == store.Waiting {
			s.Waiting++
		}
		if !t.Ended {
			continue
		}
		s.Ended++
		if t.Worked != nil {
			worked = append(worked, *t.Worked)
		}
		if t.Autonomous {
			s.Autonomous++
		}
		if t.FirstPass {
			s.FirstPass++
		}
		if t.Rounds > 0 {
			rounds = append(rounds, float64(t.Rounds))
		}
		switch store.State(t.State) {
		case store.Done:
			s.Done++
		case store.NeedsHuman:
			s.NeedsHuman++
		case store.Failed:
			s.Failed++
		case store.Cancelled:
			s.Cancelled++
		case store.NotDone:
			s.NotDone++
		}
		switch store.State(t.State) {
		case store.NeedsHuman, store.Failed, store.NotDone:
			whys[Why{State: t.State, Code: codeOf(t.Why), Why: Reason(t.Why)}]++
		}
	}
	if s.Ended > 0 {
		s.AutonomousRate = rate(s.Autonomous, s.Ended)
		s.FirstPassRate = rate(s.FirstPass, s.Ended)
	}
	if len(rounds) > 0 {
		m := median(rounds)
		s.MedianRounds = &m
	}
	s.MedianMerge, s.MedianQueued, s.MedianWorked = medianSeconds(merge), medianSeconds(queued), medianSeconds(worked)
	for w, n := range whys {
		w.N = n
		s.Whys = append(s.Whys, w)
	}
	sort.Slice(s.Whys, func(a, b int) bool {
		x, y := s.Whys[a], s.Whys[b]
		if x.N != y.N {
			return x.N > y.N
		}
		if x.State != y.State {
			return x.State < y.State
		}
		return x.Why < y.Why
	})
	sumCost(&s, tasks)
	return s
}

// mended counts what mended one pull request in the days a measures.
func (s *Summary) mended(a store.AfterMerge) {
	i := slices.IndexFunc(s.AfterMerge, func(m Mended) bool { return m.Days == a.Days })
	if i < 0 {
		i = len(s.AfterMerge)
		s.AfterMerge = append(s.AfterMerge, Mended{Days: a.Days})
	}
	m := &s.AfterMerge[i]
	m.Pulls++
	m.Fixes += len(a.Fixes)
	if len(a.Fixes) > 0 {
		m.Fixed++
	}
	if len(a.Reverts) > 0 {
		m.Reverted++
	}
	m.FixedRate = rate(m.Fixed, m.Pulls)
	slices.SortFunc(s.AfterMerge, func(a, b Mended) int { return a.Days - b.Days })
}

var digits = regexp.MustCompile(`\d+`)

// Reason is why a task ended short, without what is particular to that task, for the tasks that ended for the same
// reason to count together: the text of its code, or, of what kamar did not write, what comes before its first ": ",
// with its numbers as N.
func Reason(why string) string {
	if c := reason.CodeOf(why); c != "" {
		return c.Common()
	}
	why = strings.TrimSpace(firstLine(why))
	if before, _, ok := strings.Cut(why, ": "); ok {
		why = before
	}
	if why == "" {
		return "unknown"
	}
	return digits.ReplaceAllString(why, "N")
}

func codeOf(why string) string {
	if c := reason.CodeOf(why); c != "" {
		return string(c)
	}
	return Reason(why)
}

func rate(n, of int) *float64 {
	r := float64(n) / float64(of)
	return &r
}

func median(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func medianSeconds(xs []int64) *int64 {
	if len(xs) == 0 {
		return nil
	}
	f := make([]float64, len(xs))
	for i, x := range xs {
		f[i] = float64(x)
	}
	m := int64(median(f))
	return &m
}

func seconds(d time.Duration) *int64 {
	s := max(int64(d/time.Second), 0)
	return &s
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
