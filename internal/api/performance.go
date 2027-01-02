package api

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	// performanceWeeks is how many weeks the charts of the performance page have.
	performanceWeeks = 8
	// performanceTop is how many of the costliest works of a week it names.
	performanceTop = 5
)

// The parts of what works cost, in the order they are given in.
const (
	costBuild  = "build"  // the agent at the task, with its planner and what was cut or left unfinished
	costReview = "review" // the reviewer
	costTry    = "try"    // the agent trying its change
	costFix    = "fix"    // the agent fixing what the reviewer found, or what kamar did on reviewing its pull request
	costChecks = "checks" // the agent fixing its gates and its proofs
	costPull   = "pull"   // the agent fixing the CI, the conflicts and the moved base of its pull request
	costAsked  = "asked"  // the agent doing what the user asked later
	costLearn  = "learn"  // what it learned, and the words of its pull request
)

var costParts = []string{costBuild, costReview, costTry, costFix, costChecks, costPull, costAsked, costLearn}

// partOfRound is the part of the cost the agent of a round counts in, by why the round was needed.
var partOfRound = map[string]string{
	store.WhyTask: costBuild, store.WhyUnfinished: costBuild, store.WhyCut: costBuild,
	store.WhyReview: costFix, store.WhyMinors: costFix, store.WhyGates: costChecks, store.WhyEvidence: costChecks,
	store.WhyCI: costPull, store.WhyConflicts: costPull, store.WhyBase: costPull, store.WhyDecisions: costFix, store.WhyUser: costAsked,
}

// The stretches from an issue to production, in their order.
const (
	stretchQueue   = "queue"   // from when it was noted to its first start
	stretchWork    = "work"    // in its runs
	stretchEnter   = "enter"   // until it merged, which is what none of the others is
	stretchRelease = "release" // from its merge to production
)

var stretches = []string{stretchQueue, stretchWork, stretchEnter, stretchRelease}

// performanceView is the performance page of kamar's app: how far its work goes without the user, and what it costs, in a
// week and in the eight of its charts, the oldest first.
type performanceView struct {
	Week string `json:"week"`
	// Now is the week of today, and First the one the first thing kamar knows of ended in.
	Now   string `json:"now"`
	First string `json:"first"`
	// Repo is the repository the page is of, when one of the chosen project was asked for.
	Repo   string            `json:"repo,omitempty"`
	Weeks  []performanceWeek `json:"weeks"`
	Before performanceWeek   `json:"before"`
	// AloneOff says that no repository in sight merges on its own, and that none did in the week.
	AloneOff bool `json:"alone_off,omitempty"`
	// By says what the rows are: projects, or the repositories of the chosen one. It is empty when that has only one.
	By   string           `json:"by,omitempty"`
	Rows []performanceRow `json:"rows"`
	Cost performanceCost  `json:"cost"`
	// Steps is how long each step was at the works of the week. It is missing when kamar kept it of none.
	Steps *performanceSteps `json:"steps,omitempty"`
	Top   []historyRow      `json:"top"`
	// Slow is what kept the works of the week from going without the user, what did so to most of them first.
	Slow []slowRow `json:"slow"`
	// Agents are what each of kamar's agents did in the week, in the order a work goes through them.
	Agents []performanceAgent `json:"agents"`
}

// share is how many of some works.
type share struct {
	N  int `json:"n"`
	Of int `json:"of"`
}

func (s *share) add(yes bool) {
	s.Of++
	if yes {
		s.N++
	}
}

type performanceWeek struct {
	Week string `json:"week"`
	// Untouched are the works that went in, or ended well with no pull request, with nobody telling them anything; First
	// those whose first round was approved; and Alone the merged pull requests kamar merged with nobody asking.
	Untouched share    `json:"untouched"`
	First     share    `json:"first"`
	Alone     share    `json:"alone"`
	Lead      lead     `json:"lead"`
	Cost      *float64 `json:"cost_usd,omitempty"`
	// Median is what the one in the middle cost of the Priced works, those kamar knows the cost of.
	Median *float64 `json:"median_usd,omitempty"`
	Priced int      `json:"priced,omitempty"`
}

// lead is what the works that got to production in a week took since they were noted, in the middle one, and the stretch
// that takes the longest.
type lead struct {
	N              int    `json:"n"`
	Seconds        int64  `json:"seconds,omitempty"`
	Stretch        string `json:"stretch,omitempty"`
	StretchSeconds int64  `json:"stretch_seconds,omitempty"`
}

type performanceRow struct {
	Name string `json:"name,omitempty"`
	// Gone says it is of the repositories kamar no longer has, together.
	Gone      bool     `json:"gone,omitempty"`
	Untouched share    `json:"untouched"`
	First     share    `json:"first"`
	Alone     share    `json:"alone"`
	Cost      *float64 `json:"cost_usd,omitempty"`
	// Off says that none of its repositories merges on its own.
	Off bool `json:"off,omitempty"`
}

// performanceCost is what the works of the week cost: Works are those kamar knows the cost of.
type performanceCost struct {
	USD    *float64   `json:"usd,omitempty"`
	Works  int        `json:"works"`
	Median *float64   `json:"median_usd,omitempty"`
	Parts  []costPart `json:"parts"`
	// Reads are the times kamar read the plan's usage, which are of no project.
	Reads    int     `json:"reads,omitempty"`
	ReadsUSD float64 `json:"reads_usd,omitempty"`
}

// performanceSteps is how many seconds each step was at a work, on average over the Works kamar kept it of. One a step was
// not needed in counts in it as none.
type performanceSteps struct {
	Works int `json:"works"`
	store.Took
}

type costPart struct {
	Part string  `json:"part"`
	USD  float64 `json:"usd"`
}

// performanceWork is a work as the page counts it. Week is the one it ended in, and Shipped the one it got to production
// in, each by its place among those read, -1 for any other.
type performanceWork struct {
	row                     historyRow
	week                    int
	merged, untouched, once bool
	parts                   map[string]float64
	usd                     float64
	shipped                 int
	took                    time.Duration
	stretches               map[string]time.Duration
	// What it is told by in what slows kamar down: stepped says the user told it something, and spoken what of that is
	// kept.
	paired
	measure store.Measure
	spoken  []store.Spoken
	stepped bool
}

type performanceAsk struct {
	Project, Repo string
	// Week is a day of the week asked for, as workdayOf gives them; zero for that of today.
	Week time.Time
}

var errPerformance = errors.New("the performance page cannot say that")

func readPerformanceAsk(q url.Values) (performanceAsk, error) {
	a := performanceAsk{Project: q.Get("project"), Repo: q.Get("repo")}
	if v := q.Get("week"); v != "" {
		at, err := time.Parse(time.DateOnly, v)
		if err != nil {
			return a, fmt.Errorf("%w: week is a day such as 2026-01-26, not %q", errPerformance, v)
		}
		a.Week = at
	}
	return a, nil
}

func (s *Server) getPerformance(w http.ResponseWriter, r *http.Request) {
	a, err := readPerformanceAsk(r.URL.Query())
	var v performanceView
	if err == nil {
		v, err = s.performanceOf(r, a)
	}
	switch {
	case errors.Is(err, errNoProject), errors.Is(err, errPerformance):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

// mondayOf is the Monday of the week of a date.
func mondayOf(date time.Time) time.Time { return date.AddDate(0, 0, -(int(date.Weekday())+6)%7) }

func (s *Server) performanceOf(r *http.Request, a performanceAsk) (performanceView, error) {
	v := performanceView{Rows: []performanceRow{}, Top: []historyRow{}, Slow: []slowRow{}, Agents: []performanceAgent{}}
	shipping, err := s.Tools.Shipping(r.Context())
	if err != nil {
		return v, err
	}
	h, err := s.historyReads(r.Context(), a.Project, shipping)
	if err != nil {
		return v, err
	}
	first, err := h.first()
	if err != nil {
		return v, err
	}
	now := mondayOf(workdayOf(h.now, h.loc))
	week := now
	if !a.Week.IsZero() && a.Week.Before(now) {
		week = mondayOf(a.Week)
	}
	last := now
	if week.Before(now.AddDate(0, 0, -7*(performanceWeeks-1))) {
		last = week
	}
	// One more week than those of the charts, for the first of them to have the one before.
	weeks := make([]time.Time, performanceWeeks+1)
	for i := range weeks {
		weeks[i] = last.AddDate(0, 0, -7*(performanceWeeks-i))
	}
	v.Week, v.Now, v.First = week.Format(time.DateOnly), now.Format(time.DateOnly), mondayOf(workdayOf(first, h.loc)).Format(time.DateOnly)

	// A repository only filters within its project: not after another is chosen, nor with none.
	repos := map[string]bool{}
	for _, rp := range h.cfg.Repos {
		if name := s.Tools.RepoOf(r.Context(), rp.Source); h.here(rp.InProject()) {
			repos[strings.ToLower(name)] = rp.MergesSafe()
			if a.Project != "" && strings.EqualFold(name, a.Repo) {
				v.Repo = name
			}
		}
	}
	works, err := h.measured(weeks)
	if err != nil {
		return v, err
	}
	all := slices.DeleteFunc(works, func(w performanceWork) bool { return !h.here(w.row.Project) })
	seen := all
	if v.Repo != "" {
		seen = nil
		for _, w := range all {
			if strings.EqualFold(w.row.Repo, v.Repo) {
				seen = append(seen, w)
			}
		}
	}
	at := slices.IndexFunc(weeks, week.Equal)
	for i, monday := range weeks {
		sum := sumWeek(monday, i, seen)
		if i > 0 {
			v.Weeks = append(v.Weeks, sum)
		}
		if i == at-1 {
			v.Before = sum
		}
	}
	chosen := sumWeek(week, at, seen)
	v.AloneOff = chosen.Alone.N == 0 && allOff(repos, v.Repo)
	switch {
	case a.Project == "":
		v.By = "project"
	case len(repos) > 1:
		v.By = "repo"
	}
	if v.By != "" {
		v.Rows = h.performanceRows(v.By, at, all, repos)
	}
	v.Cost, v.Top = costOfWeek(at, seen)
	v.Steps = stepsOfWeek(at, seen)
	if v.Slow, err = h.slowOf(at, seen); err != nil {
		return v, err
	}
	if v.Agents, err = h.agentsOf(at, seen, v.Repo, week.Equal(now)); err != nil {
		return v, err
	}
	if a.Project == "" {
		from, to := workdayStart(week, h.loc), workdayStart(week.AddDate(0, 0, 7), h.loc)
		reads, err := s.Store.UsageReads(from)
		if err != nil {
			return v, err
		}
		for _, rd := range reads {
			if !rd.At.Before(from) && rd.At.Before(to) {
				v.Cost.Reads++
				v.Cost.ReadsUSD = dollars(v.Cost.ReadsUSD + rd.USD)
			}
		}
	}
	return v, nil
}

// allOff says whether none of repos, by their names in lower case, merges on its own, or whether the one called repo does
// not. With none there is nothing to turn on.
func allOff(repos map[string]bool, repo string) bool {
	if repo != "" {
		return !repos[strings.ToLower(repo)]
	}
	for _, on := range repos {
		if on {
			return false
		}
	}
	return len(repos) > 0
}

// measured are the works that ended or got to production in weeks, given by their Mondays, of every project.
func (h *historyReads) measured(weeks []time.Time) ([]performanceWork, error) {
	bounds := make([]time.Time, len(weeks)+1)
	for i, monday := range weeks {
		bounds[i] = workdayStart(monday, h.loc)
	}
	bounds[len(weeks)] = workdayStart(weeks[len(weeks)-1].AddDate(0, 0, 7), h.loc)
	from, to := bounds[0], bounds[len(weeks)]
	weekAt := func(at time.Time) int {
		if at.Before(from) || !at.Before(to) {
			return -1
		}
		i, exact := slices.BinarySearchFunc(bounds, at, time.Time.Compare)
		if !exact {
			i--
		}
		return i
	}
	pulls, err := h.Store.PullsEnded(from, to)
	if err != nil {
		return nil, err
	}
	released, err := h.releasedIn(from, to)
	if err != nil {
		return nil, err
	}
	var ids, urls []string
	for _, p := range slices.Concat(pulls, released) {
		if p.TaskID != "" {
			ids = append(ids, p.TaskID)
		}
		if p.Pull.URL != "" {
			urls = append(urls, p.Pull.URL)
		}
	}
	tasks, err := h.Store.TasksEnded(from, to, ids, urls)
	if err != nil {
		return nil, err
	}
	paired, err := h.pairs(tasks, nil)
	if err != nil {
		return nil, err
	}
	ids = ids[:0]
	var issues []string
	for _, t := range tasks {
		ids = append(ids, t.ID)
		if t.OwnIssue != "" {
			issues = append(issues, t.OwnIssue)
		}
	}
	measures, err := h.Store.Measures(ids)
	if err != nil {
		return nil, err
	}
	spoken, err := h.Store.SpokenTo(ids)
	if err != nil {
		return nil, err
	}
	noted, err := h.Store.IssuesNoted(issues)
	if err != nil {
		return nil, err
	}
	var out []performanceWork
	for _, p := range paired {
		row, ends := h.work(p)
		if !ends {
			continue
		}
		w := performanceWork{row: row, week: weekAt(row.At), shipped: -1, paired: p, measure: measures[p.task.ID], spoken: spoken[p.task.ID]}
		w.count()
		if at, ok := h.shipping.Since(p.pull); p.followed && ok {
			if w.shipped = weekAt(at); w.shipped >= 0 {
				since, ok := noted[p.task.OwnIssue]
				if !ok || since.After(p.task.Created) {
					since = p.task.Created
				}
				w.time(p.task, since, *p.pull.Pull.Merged, at)
			}
		}
		if w.week >= 0 || w.shipped >= 0 {
			out = append(out, w)
		}
	}
	return out, nil
}

// releasedIn are the pull requests that a release made from from until to may have taken to production, whenever they
// merged.
func (h *historyReads) releasedIn(from, to time.Time) ([]store.Pull, error) {
	var refs []store.PullRef
	// before has, of each repository that publishes from a branch, when the last release before from was made.
	before := map[string]time.Time{}
	releases := map[string]bool{}
	for _, rl := range h.shipping.Releases {
		switch _, known := before[rl.Repo]; {
		case !rl.At.Before(to):
		case !rl.At.Before(from):
			releases[rl.Repo] = true
			for _, n := range rl.Pulls {
				refs = append(refs, store.PullRef{Repo: rl.Repo, Number: n})
			}
		case !known:
			before[rl.Repo] = rl.At
		}
	}
	out, err := h.Store.PullsNamed(refs)
	if err != nil {
		return nil, err
	}
	for _, rp := range h.cfg.Repos {
		name := h.Tools.RepoOf(h.ctx, rp.Source)
		if rp.Release.Branch == "" || !releases[name] {
			continue
		}
		pulls, err := h.Store.PullsMergedSince(name, before[name], false)
		if err != nil {
			return nil, err
		}
		out = append(out, pulls...)
	}
	return out, nil
}

// count says how a work went and what it cost, by what is kept of its report and whether the user told it anything.
func (w *performanceWork) count() {
	m := w.measure
	w.stepped = len(w.spoken) > 0
	w.parts = map[string]float64{costBuild: m.PlanUSD, costLearn: m.LearnUSD + m.NotesUSD}
	for _, rd := range m.Rounds {
		w.parts[partOfRound[rd.Why]] += rd.USD
		w.parts[costTry] += rd.TrialUSD
		w.parts[costReview] += rd.ReviewUSD
		// Before kamar kept who had a task go on, only its rounds say so.
		w.stepped = w.stepped || rd.Why == store.WhyUser || rd.Said != ""
	}
	for _, usd := range w.parts {
		w.usd += usd
	}
	if w.usd = dollars(w.usd); w.usd > 0 {
		w.row.Cost = &w.usd
	} else {
		w.row.Cost = nil
	}
	w.merged = slices.Contains([]string{historyProduction, historyToRelease, historyMerged}, w.row.Kind)
	well := w.merged || w.row.Kind == historyReport || w.row.Kind == historyDone && w.row.WhyCode != reason.Publishing
	w.untouched = well && !w.stepped
	w.once = m.First == store.FirstApproved || m.First == store.FirstUnjudged && w.row.State == store.Done
}

// time says what a work took from when it was noted to production, and each of its stretches.
func (w *performanceWork) time(t store.Task, noted, merged, shipped time.Time) {
	start := firstStart(t)
	worked := t.Worked
	if worked == 0 && !start.IsZero() && t.Finished.After(start) {
		// One that ended before kamar kept its time at work: its last run is what it knows.
		worked = t.Finished.Sub(t.Started)
	}
	w.took = max(shipped.Sub(noted), 0)
	left := w.took
	take := func(name string, d time.Duration) {
		d = min(max(d, 0), left)
		w.stretches[name] = d
		left -= d
	}
	w.stretches = map[string]time.Duration{}
	take(stretchRelease, shipped.Sub(merged))
	if !start.IsZero() {
		take(stretchQueue, start.Sub(noted))
	}
	take(stretchWork, worked)
	w.stretches[stretchEnter] = left
}

// counts says whether a work is in the shares: what was cancelled, or closed on purpose, only cost.
func (w performanceWork) counts() bool { return w.row.Kind != historyCancelled }

func sumWeek(monday time.Time, at int, works []performanceWork) performanceWeek {
	v := performanceWeek{Week: monday.Format(time.DateOnly)}
	var took []time.Duration
	var costs []float64
	each := map[string][]time.Duration{}
	for _, w := range works {
		if w.week == at {
			addShares(w, &v.Untouched, &v.First, &v.Alone)
			v.Cost = plus(v.Cost, w.usd)
			if w.usd > 0 {
				costs = append(costs, w.usd)
			}
		}
		if w.shipped == at {
			took = append(took, w.took)
			for name, d := range w.stretches {
				each[name] = append(each[name], d)
			}
		}
	}
	if v.Priced = len(costs); v.Priced > 0 {
		median := dollars(middle(costs))
		v.Median = &median
	}
	if v.Lead.N = len(took); v.Lead.N == 0 {
		return v
	}
	v.Lead.Seconds = int64(middle(took) / time.Second)
	for _, name := range stretches {
		if s := int64(middle(each[name]) / time.Second); s > v.Lead.StretchSeconds {
			v.Lead.Stretch, v.Lead.StretchSeconds = name, s
		}
	}
	return v
}

func addShares(w performanceWork, untouched, first, alone *share) {
	if !w.counts() {
		return
	}
	untouched.add(w.untouched)
	first.add(w.once)
	if w.merged {
		alone.add(w.row.Alone)
	}
}

// plus adds a cost to a sum, which has none until something says what it cost.
func plus(sum *float64, usd float64) *float64 {
	if usd == 0 {
		return sum
	}
	if sum != nil {
		usd = dollars(usd + *sum)
	}
	return &usd
}

// dollars rounds a sum of costs to a millionth of a dollar, which leaves out what adding floats adds.
func dollars(usd float64) float64 { return math.Round(usd*1e6) / 1e6 }

// middle is the median of some numbers, of which there is one at least.
func middle[T time.Duration | float64](all []T) T {
	all = slices.Sorted(slices.Values(all))
	if n := len(all); n%2 == 0 {
		return (all[n/2-1] + all[n/2]) / 2
	}
	return all[len(all)/2]
}

// performanceRows are the projects, or the repositories of one, with something in the week, the one with most works first
// and those kamar no longer has last.
func (h *historyReads) performanceRows(by string, at int, works []performanceWork, repos map[string]bool) []performanceRow {
	rows := []performanceRow{}
	index := map[string]int{}
	for _, w := range works {
		// One given up on before it started neither counts nor cost: there is nothing to say of it.
		if w.week != at || !w.counts() && w.usd == 0 {
			continue
		}
		name := w.row.Project
		if by == "repo" {
			name = w.row.Repo
		}
		key := strings.ToLower(name)
		i, ok := index[key]
		if !ok {
			i = len(rows)
			index[key] = i
			rows = append(rows, performanceRow{Name: name, Gone: w.row.Project == ""})
		}
		r := &rows[i]
		addShares(w, &r.Untouched, &r.First, &r.Alone)
		r.Cost = plus(r.Cost, w.usd)
	}
	for i := range rows {
		r := &rows[i]
		of := map[string]bool{}
		for repo, on := range repos {
			if by == "repo" && strings.EqualFold(repo, r.Name) || by == "project" && h.projects[repo] == r.Name {
				of[repo] = on
			}
		}
		r.Off = r.Alone.N == 0 && allOff(of, "")
	}
	slices.SortStableFunc(rows, func(x, y performanceRow) int {
		if x.Gone != y.Gone {
			if x.Gone {
				return 1
			}
			return -1
		}
		if n := y.Untouched.Of - x.Untouched.Of; n != 0 {
			return n
		}
		return strings.Compare(x.Name, y.Name)
	})
	return rows
}

// costOfWeek is what the works of a week cost, and the costliest of them.
func costOfWeek(at int, works []performanceWork) (performanceCost, []historyRow) {
	c := performanceCost{Parts: []costPart{}}
	top := []historyRow{}
	var each []float64
	parts := map[string]float64{}
	for _, w := range works {
		if w.week != at || w.usd == 0 {
			continue
		}
		c.USD, c.Works = plus(c.USD, w.usd), c.Works+1
		each = append(each, w.usd)
		top = append(top, w.row)
		for name, usd := range w.parts {
			parts[name] += usd
		}
	}
	if len(each) == 0 {
		return c, top
	}
	median := dollars(middle(each))
	c.Median = &median
	for _, name := range costParts {
		if usd := dollars(parts[name]); usd > 0 {
			c.Parts = append(c.Parts, costPart{Part: name, USD: usd})
		}
	}
	slices.SortStableFunc(top, func(x, y historyRow) int {
		switch {
		case *x.Cost > *y.Cost:
			return -1
		case *x.Cost < *y.Cost:
			return 1
		}
		return latestRow(x, y)
	})
	return c, top[:min(len(top), performanceTop)]
}

// stepsOfWeek is how long each step was at the works that ended in a week and count.
func stepsOfWeek(at int, works []performanceWork) *performanceSteps {
	var s performanceSteps
	for _, w := range works {
		took := w.measure.Took
		if w.week != at || !w.counts() || took == nil {
			continue
		}
		s.Works++
		s.Prepare += took.Prepare
		s.Build += took.Build
		s.Check += took.Check
		s.Try += took.Try
		s.Review += took.Review
	}
	if s.Works == 0 {
		return nil
	}
	for _, sum := range []*float64{&s.Prepare, &s.Build, &s.Check, &s.Try, &s.Review} {
		*sum = math.Round(*sum / float64(s.Works))
	}
	return &s
}
