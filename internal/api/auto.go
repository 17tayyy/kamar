package api

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	guards "github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	// autoDays is how many days the week of what is automatic has, today the first.
	autoDays = 7
	// autoRuns is how many of the last times each has.
	autoRuns = 30
	// saidMost is how long the first sentence of a report may be, in characters.
	saidMost = 200
)

// The bar of a time something automatic ran: what the row draws of how it went.
const (
	barGood    = "good"
	barNothing = "nothing"
	barFlaky   = "flaky"
	barGoing   = "going"
	barBad     = "bad"
)

// How a time went, which the app says in its own words.
const (
	// It went well: with a report, a pull request, open or merged, or a change with none, or a guard told of it.
	howReport = "report"
	howPull   = "pull"
	howDone   = "done"
	howTold   = "told"
	// Nothing came of it: the agent changed nothing, the task before had not ended, or GitHub did not start the CI for
	// billing.
	howUnchanged = "unchanged"
	howOverlap   = "overlap"
	howBilling   = "billing"
	// Nothing came of it either, for the user or a cap.
	howCancelled = "cancelled"
	howClosed    = "closed"
	howRemoved   = "removed"
	howCapped    = "capped"
	// A guard ran again what failed, and it passed.
	howFlaky = "flaky"
	// Its task has not ended, or has yet to start.
	howRunning  = "running"
	howQueued   = "queued"
	howAsks     = "asks"
	howQuestion = "question"
	howWaiting  = "waiting"
	// It did not work out: its task, or making it.
	howFailed = "failed"
	howUnmade = "unmade"
)

var barOf = map[string]string{
	howReport: barGood, howPull: barGood, howDone: barGood, howTold: barGood,
	howUnchanged: barNothing, howOverlap: barNothing, howBilling: barNothing,
	howCancelled: barNothing, howClosed: barNothing, howRemoved: barNothing, howCapped: barNothing,
	howFlaky:   barFlaky,
	howRunning: barGoing, howQueued: barGoing, howAsks: barGoing, howQuestion: barGoing, howWaiting: barGoing,
	howFailed: barBad, howUnmade: barBad,
}

// autoView is all that kamar does on its own, whole: what comes due in the next days, the scheduled tasks and the guards.
type autoView struct {
	Today string `json:"today"`
	// Turns is when today ends, for the page to ask again.
	Turns     time.Time      `json:"turns"`
	Week      []autoDay      `json:"week"`
	Schedules []autoSchedule `json:"schedules"`
	Guards    []autoGuard    `json:"guards"`
	Options   autoOptions    `json:"options"`
}

// autoOptions is what a scheduled task or a guard can be changed to, and what a new guard of each kind is at first.
type autoOptions struct {
	Repos    []autoRepo `json:"repos"`
	Machines []string   `json:"machines"`
	Trackers []string   `json:"trackers"`
	Kinds    []autoKind `json:"kinds"`
}

type autoRepo struct {
	Repo    string `json:"repo"`
	Project string `json:"project,omitempty"`
}

type autoKind struct {
	Kind  string `json:"kind"`
	Start string `json:"start"`
	Cap   int    `json:"cap,omitempty"`
	Days  int    `json:"days,omitempty"`
}

type autoDay struct {
	Day string    `json:"day"`
	Due []autoDue `json:"due"`
}

// autoDue is a scheduled task that comes due in a day, or that came due in it, with how that went. One that comes due
// every few hours is once in each day, and says how often in Every.
type autoDue struct {
	autoMoment
	Schedule string   `json:"schedule"`
	Every    string   `json:"every,omitempty"`
	Run      *autoRun `json:"run,omitempty"`
}

// autoMoment is a time with its day and its hour in kamar's zone, which a browser may not know.
type autoMoment struct {
	At   time.Time `json:"at"`
	Day  string    `json:"day"`
	Hour string    `json:"hour"`
}

type autoSchedule struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Repo    string      `json:"repo"`
	Project string      `json:"project,omitempty"`
	Text    string      `json:"text"`
	When    config.When `json:"when"`
	Start   string      `json:"start"`
	Machine string      `json:"machine,omitempty"`
	Report  bool        `json:"report,omitempty"`
	On      bool        `json:"on"`
	Next    *autoMoment `json:"next,omitempty"`
	// Busy is the task it made last while that has not ended, which keeps it from making another.
	Busy *autoBusy `json:"busy,omitempty"`
	Runs []autoRun `json:"runs"`
}

// autoBusy is a task and where it stands: running, queued, or waiting for the user.
type autoBusy struct {
	Task string `json:"task"`
	How  string `json:"how"`
}

type autoGuard struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Repos are those it looks at, every one of kamar's when there are none, and Projects the projects they are in.
	Repos    []string `json:"repos"`
	Projects []string `json:"projects"`
	Start    string   `json:"start"`
	// Cap is also of one that only tells, for when it does more.
	Cap     int    `json:"cap,omitempty"`
	Machine string `json:"machine,omitempty"`
	On      bool   `json:"on"`
	Source  string `json:"source,omitempty"`
	Days    int    `json:"days,omitempty"`
	// Stopped is why kamar no longer tries it, and Problem the error that kept it from looking this time.
	Stopped *autoStopped `json:"stopped,omitempty"`
	Problem string       `json:"problem,omitempty"`
	Runs    []autoRun    `json:"runs"`
	// Waiting are what it keeps for when its cap allows, in the order it takes them.
	Waiting []autoRun `json:"waiting,omitempty"`
}

type autoStopped struct {
	Key   string     `json:"key"`
	Fix   string     `json:"fix"`
	Why   string     `json:"why"`
	Times int        `json:"times"`
	Since autoMoment `json:"since"`
	// Source is the repository whose key it lacks, when it is known.
	Source string `json:"source,omitempty"`
}

// autoRun is a time something automatic ran and how it went.
type autoRun struct {
	autoMoment
	Key string `json:"key"`
	Bar string `json:"bar"`
	How string `json:"how"`
	// Says is the first sentence of its report, the title of its pull request, or what set a guard off.
	Says   string `json:"says,omitempty"`
	Why    string `json:"why,omitempty"`
	Merged bool   `json:"merged,omitempty"`
	Hand   bool   `json:"hand,omitempty"`
	Repo   string `json:"repo,omitempty"`
	// Subject is what a guard's task is about, and Errors how many errors it looks into when they are more than one.
	Subject string `json:"subject,omitempty"`
	Errors  int    `json:"errors,omitempty"`
	// What it opens: its task, else the pull request it is about, else an address elsewhere.
	Task string `json:"task,omitempty"`
	Pull string `json:"pull,omitempty"`
	URL  string `json:"url,omitempty"`
}

func (s *Server) getAuto(w http.ResponseWriter, r *http.Request) {
	v, err := s.auto(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, v)
}

// autoReads is what the scheduled tasks and the guards are told with.
type autoReads struct {
	*Server
	ctx      context.Context
	loc      *time.Location
	now      time.Time
	projects map[string]string
	runs     map[string][]store.ScheduleRun
	last     map[string]string
	times    map[string][]store.GuardRun
	waiting  map[string][]store.GuardRun
	tasks    map[string]autoTask
	// pulls are those kamar follows, by pullKeyOf in lower case.
	pulls map[string]bool
}

// autoTask is a task with the pull request it goes by, and the start of its report when it ended with one.
type autoTask struct {
	store.Task
	pull     store.Pull
	followed bool
	in       bool
	said     string
}

func (s *Server) auto(ctx context.Context) (autoView, error) {
	cfg := s.Config.Get()
	a := &autoReads{Server: s, ctx: ctx, loc: zoneOf(cfg), now: s.now(), projects: map[string]string{}, runs: map[string][]store.ScheduleRun{}, last: map[string]string{},
		times: map[string][]store.GuardRun{}, waiting: map[string][]store.GuardRun{}, tasks: map[string]autoTask{}, pulls: map[string]bool{}}
	for _, rp := range cfg.Repos {
		a.projects[rp.Source] = rp.InProject()
	}
	today := dateOf(a.now, a.loc)
	v := autoView{Today: today.Format(time.DateOnly), Turns: startOf(today.AddDate(0, 0, 1), a.loc), Week: []autoDay{}, Schedules: []autoSchedule{}, Guards: []autoGuard{}}
	schedules, err := s.Store.Schedules()
	if err != nil {
		return v, err
	}
	guards, err := s.Store.Guards()
	if err != nil {
		return v, err
	}
	if err := a.read(schedules, guards); err != nil {
		return v, err
	}
	for _, sc := range schedules {
		v.Schedules = append(v.Schedules, a.schedule(sc))
	}
	for _, g := range guards {
		view, err := a.guard(g)
		if err != nil {
			return v, err
		}
		v.Guards = append(v.Guards, view)
	}
	v.Week = a.week(schedules, today)
	v.Options, err = s.autoOptions(ctx, cfg)
	return v, err
}

func (s *Server) autoOptions(ctx context.Context, cfg config.Config) (autoOptions, error) {
	v := autoOptions{Repos: []autoRepo{}, Machines: []string{}, Trackers: []string{}}
	for _, rp := range cfg.Repos {
		v.Repos = append(v.Repos, autoRepo{Repo: s.Tools.RepoOf(ctx, rp.Source), Project: rp.InProject()})
	}
	for _, t := range cfg.Errors {
		v.Trackers = append(v.Trackers, t.Name)
	}
	for _, kind := range store.GuardKinds {
		g := store.NewGuard(kind)
		v.Kinds = append(v.Kinds, autoKind{Kind: kind, Start: string(g.Start), Cap: g.Cap, Days: g.Days})
	}
	machines, err := s.Store.Machines()
	for _, m := range machines {
		if m.Worker() {
			v.Machines = append(v.Machines, m.Name)
		}
	}
	return v, err
}

// read brings the last times of each and, at once, the tasks they made with their pull requests.
func (a *autoReads) read(schedules []store.Schedule, guards []store.Guard) (err error) {
	var ids []string
	var refs []store.PullRef
	for _, sc := range schedules {
		if a.runs[sc.ID], err = a.Store.ScheduleRuns(sc.ID, autoRuns); err != nil {
			return err
		}
		if a.last[sc.ID], err = a.Store.LastScheduleTask(sc.ID); err != nil {
			return err
		}
		ids = append(ids, a.last[sc.ID])
		for _, r := range a.runs[sc.ID] {
			ids = append(ids, r.Task)
		}
	}
	for _, g := range guards {
		if a.times[g.ID], err = a.Store.GuardTimes(g.ID, autoRuns); err != nil {
			return err
		}
		if a.waiting[g.ID], err = a.Store.GuardWaitingRuns(g.ID); err != nil {
			return err
		}
		for _, r := range a.times[g.ID] {
			ids = append(ids, r.Task)
			if ref, ok := pullAt(r.URL); ok && r.Task == "" {
				refs = append(refs, ref)
			}
		}
	}
	slices.Sort(ids)
	ids = slices.DeleteFunc(slices.Compact(ids), func(id string) bool { return id == "" })
	return a.readTasks(ids, refs)
}

func (a *autoReads) readTasks(ids []string, refs []store.PullRef) error {
	tasks, err := a.Store.TasksNamed(ids)
	if err != nil {
		return err
	}
	own := map[string]string{}
	for _, t := range tasks {
		if ref, ok := pullAt(t.PRURL); ok {
			refs = append(refs, ref)
			own[t.ID] = pullKeyOf(ref.Repo, ref.Number)
		}
	}
	named, err := a.Store.PullsNamed(refs)
	if err != nil {
		return err
	}
	came, err := a.Store.PullsOfTasks(ids)
	if err != nil {
		return err
	}
	byKey, byTask := map[string]store.Pull{}, map[string][]store.Pull{}
	for _, p := range named {
		byKey[pullKeyOf(p.Repo, p.Pull.Number)] = p
		a.pulls[strings.ToLower(pullKeyOf(p.Repo, p.Pull.Number))] = true
	}
	for _, p := range came {
		byTask[p.TaskID] = append(byTask[p.TaskID], p)
	}
	said, err := a.saidIn(tasks)
	if err != nil {
		return err
	}
	pairs := make([]paired, len(tasks))
	for i, t := range tasks {
		p, ok := pullOfTask(byKey, own[t.ID], byTask[t.ID])
		pairs[i] = paired{task: t, pull: p, followed: ok}
	}
	if err := a.markIn(pairs); err != nil {
		return err
	}
	for _, p := range pairs {
		a.tasks[p.task.ID] = autoTask{Task: p.task, pull: p.pull, followed: p.followed, in: p.in, said: said[p.task.ID]}
	}
	return nil
}

// pullAt is the pull request an address of GitHub is of.
func pullAt(address string) (store.PullRef, bool) {
	at, n, ok := strings.Cut(address, "/pull/")
	if !ok {
		return store.PullRef{}, false
	}
	number := 0
	for _, d := range n {
		if d < '0' || d > '9' {
			break
		}
		number = number*10 + int(d-'0')
	}
	name, ok := github.ParseRemote(at)
	return store.PullRef{Repo: name.String(), Number: number}, ok && number > 0
}

// saidIn is the first sentence of the report each of tasks ended with. A report is read once, as it may be long, and its
// sentence kept for as long as the task ends when it did.
func (s *Server) saidIn(tasks []store.Task) (map[string]string, error) {
	out, ends := map[string]string{}, map[string]string{}
	var unread []string
	s.mu.Lock()
	for _, t := range tasks {
		if t.State != store.Done || !t.ReportOnly {
			continue
		}
		ends[t.ID] = t.ID + " " + t.Finished.UTC().Format(time.RFC3339)
		if said, ok := s.said[ends[t.ID]]; ok {
			out[t.ID] = said
		} else {
			unread = append(unread, t.ID)
		}
	}
	s.mu.Unlock()
	read, err := s.Store.Written(unread)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.said == nil {
		s.said = map[string]string{}
	}
	for id, text := range read {
		out[id] = firstSentence(text)
		s.said[ends[id]] = out[id]
	}
	return out, nil
}

func (a *autoReads) moment(at time.Time) autoMoment {
	in := at.In(a.loc)
	return autoMoment{At: at, Day: in.Format(time.DateOnly), Hour: in.Format("15:04")}
}

func (a *autoReads) schedule(sc store.Schedule) autoSchedule {
	v := autoSchedule{ID: sc.ID, Name: sc.Name, Repo: a.Tools.RepoOf(a.ctx, sc.Source), Project: a.projects[sc.Source], Text: sc.Text, When: sc.When, Start: string(sc.Start),
		Machine: sc.Machine, Report: sc.Report, On: sc.On, Runs: []autoRun{}}
	if sc.On && !sc.Next.IsZero() {
		next := a.moment(sc.Next)
		v.Next = &next
	}
	if t, ok := a.tasks[a.last[sc.ID]]; ok && !store.Ended(t.State) {
		v.Busy = &autoBusy{Task: t.ID, How: howAsks}
		switch how, _, _ := a.wentBy(t); how {
		case howRunning, howQueued:
			v.Busy.How = how
		}
	}
	for _, r := range a.runs[sc.ID] {
		v.Runs = append(v.Runs, a.run(r))
	}
	return v
}

// run is how a time a scheduled task ran went.
func (a *autoReads) run(r store.ScheduleRun) autoRun {
	v := autoRun{autoMoment: a.moment(r.At), Key: "run:" + r.Schedule + ":" + r.At.UTC().Format(time.RFC3339), Hand: r.By == store.ByHand}
	switch {
	case r.Task != "":
		a.byTask(&v, r.Task)
	case strings.HasPrefix(r.Skipped, store.SkippedBefore):
		v.How = howOverlap
	default:
		v.How, v.Why = howUnmade, r.Skipped
	}
	v.Bar = barOf[v.How]
	return v
}

// byTask has v say how the task it made went, and lead to it while there is one.
func (a *autoReads) byTask(v *autoRun, id string) {
	t, ok := a.tasks[id]
	if !ok {
		v.How = howRemoved
		return
	}
	v.Task = id
	v.How, v.Says, v.Why = a.wentBy(t)
	v.Merged = v.How == howPull && t.followed && t.pull.Pull.Merged != nil
}

// wentBy is how a task went, with what there is to say of it, or why it did not work out.
func (a *autoReads) wentBy(t autoTask) (how, says, why string) {
	title := firstLine(t.Text, 120)
	if t.followed && t.pull.Pull.Title != "" {
		title = t.pull.Pull.Title
	}
	out := outlineOf(t.Task)
	if why = t.Error; why == "" {
		why = out.Why
	}
	switch t.State {
	case store.Backlog:
		if t.Start == store.Ask {
			return howAsks, "", ""
		}
		return howQueued, "", ""
	case store.Queued:
		return howQueued, "", ""
	case store.Waiting:
		return howQuestion, "", ""
	case store.Done:
		switch {
		case t.followed && t.pull.Pull.Merged == nil && !t.pull.Pull.Open():
			return howClosed, title, ""
		case t.followed, t.PRNumber != 0, t.Publishing:
			return howPull, title, ""
		case t.ReportOnly:
			return howReport, t.said, ""
		}
		return howDone, title, ""
	case store.Cancelled:
		switch {
		case t.followed && t.pull.Pull.Merged != nil:
			return howPull, title, ""
		case t.Stopped != nil && t.Stopped.By == store.StopByKamar:
			return howFailed, "", firstOf(t.Stopped.Reason, why)
		}
		return howCancelled, "", ""
	case store.Failed, store.NotDone, store.NeedsHuman:
		switch {
		case t.in:
			return howPull, title, ""
		case t.State == store.NeedsHuman && out.Decision != nil:
			return howQuestion, "", ""
		case reason.CodeOf(why) == reason.NoChanges:
			return howUnchanged, "", ""
		}
		return howFailed, "", why
	}
	return howRunning, "", ""
}

func (a *autoReads) guard(g store.Guard) (autoGuard, error) {
	v := autoGuard{ID: g.ID, Name: g.Name, Kind: g.Kind, Repos: []string{}, Projects: []string{}, Start: string(g.Start), Machine: g.Machine, On: g.On, Source: g.Source,
		Cap: g.Cap, Days: g.Days, Runs: []autoRun{}}
	for _, source := range g.Repos {
		v.Repos = append(v.Repos, a.Tools.RepoOf(a.ctx, source))
		if p := a.projects[source]; p != "" && !slices.Contains(v.Projects, p) {
			v.Projects = append(v.Projects, p)
		}
	}
	if g.On {
		alert, err := a.Store.AlertOf(guards.AlertKey(g.ID))
		if err != nil {
			return v, err
		}
		if alert != nil {
			v.Stopped = &autoStopped{Key: alert.Key, Fix: alert.Fix, Why: alert.Why, Times: alert.Times, Since: a.moment(alert.Since), Source: alert.Source}
		} else if v.Problem, _, err = a.Store.Flag(guards.Problem(g.ID)); err != nil {
			return v, err
		}
	}
	v.Runs = append(v.Runs, a.together(g, a.times[g.ID])...)
	v.Waiting = a.together(g, a.waiting[g.ID])
	return v, nil
}

// together are the times of a guard's runs, in the order they come: the errors looked into together are one.
func (a *autoReads) together(g store.Guard, runs []store.GuardRun) []autoRun {
	var order []string
	groups := map[string][]store.GuardRun{}
	for _, r := range runs {
		key := firstOf(r.Incident, r.Key)
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], r)
	}
	var out []autoRun
	for _, key := range order {
		out = append(out, a.time(g, groups[key]))
	}
	return out
}

// time is how a time a guard went off went, by its runs, told by the first of them.
func (a *autoReads) time(g store.Guard, runs []store.GuardRun) autoRun {
	first := slices.MinFunc(runs, func(x, y store.GuardRun) int { return int(x.Seq - y.Seq) })
	at, task := first.At, first.Task
	for _, r := range runs {
		if at = latestOf(at, r.At, r.TaskedAt); task == "" {
			task = r.Task
		}
	}
	v := autoRun{autoMoment: a.moment(at), Key: "time:" + first.Key, Repo: first.Repo, Subject: first.Subject}
	if len(runs) > 1 {
		v.Errors = len(runs)
	}
	switch {
	case first.Outcome == store.GuardWaiting:
		v.How = howWaiting
	case task != "":
		a.byTask(&v, task)
	case first.Outcome == store.GuardFlaky:
		v.How, v.Says = howFlaky, firstOf(first.Detail, first.Subject)
	case first.Outcome == store.GuardBilling:
		v.How = howBilling
	case first.Outcome == store.GuardCapped:
		v.How = howCapped
	case first.Outcome == store.GuardTold:
		v.How, v.Says = howTold, first.Subject
	default:
		// What made a task has it: one with none lost it.
		v.How = howRemoved
	}
	if v.Task == "" {
		v.URL = first.URL
		if ref, ok := pullAt(first.URL); ok && a.pulls[strings.ToLower(pullKeyOf(ref.Repo, ref.Number))] {
			v.Pull = pullKeyOf(ref.Repo, ref.Number)
		}
	}
	v.Bar = barOf[v.How]
	return v
}

func firstOf(texts ...string) string {
	for _, text := range texts {
		if text != "" {
			return text
		}
	}
	return ""
}

func latestOf(at time.Time, others ...time.Time) time.Time {
	for _, o := range others {
		if o.After(at) {
			at = o
		}
	}
	return at
}

// week are the next days from today, each with what comes due in it of the scheduled tasks that are on. Of today, also
// what came due already, but for what the user ran by hand.
func (a *autoReads) week(schedules []store.Schedule, today time.Time) []autoDay {
	days := make([]autoDay, autoDays)
	at := map[string]int{}
	for i := range days {
		days[i] = autoDay{Day: today.AddDate(0, 0, i).Format(time.DateOnly), Due: []autoDue{}}
		at[days[i].Day] = i
	}
	end := startOf(today.AddDate(0, 0, autoDays), a.loc)
	for _, sc := range schedules {
		if !sc.On {
			continue
		}
		often := ""
		if every, err := sc.When.Interval(); err == nil && every < 24*time.Hour {
			often = sc.When.Every
		}
		add := func(d autoDue) {
			i, ok := at[d.Day]
			if !ok {
				return
			}
			d.Schedule, d.Every = sc.ID, often
			if often != "" {
				if same := slices.IndexFunc(days[i].Due, func(o autoDue) bool { return o.Schedule == sc.ID }); same >= 0 {
					return
				}
			}
			days[i].Due = append(days[i].Due, d)
		}
		// The runs come the newest first, which is the one that tells a day of several.
		for _, r := range a.runs[sc.ID] {
			if r.By == store.ByTime && dateOf(r.At, a.loc).Equal(today) {
				run := a.run(r)
				add(autoDue{autoMoment: run.autoMoment, Run: &run})
			}
		}
		for _, next := range a.dues(sc, end) {
			add(autoDue{autoMoment: a.moment(next)})
		}
	}
	for _, d := range days {
		slices.SortStableFunc(d.Due, func(x, y autoDue) int { return x.At.Compare(y.At) })
	}
	return days
}

// dues are the times a scheduled task comes due from now until end. One whose time passed while kamar was off comes due
// now.
func (a *autoReads) dues(sc store.Schedule, end time.Time) []time.Time {
	var out []time.Time
	next := sc.Next
	if next.IsZero() {
		return nil
	}
	for next.Before(end) {
		after := latestOf(next, a.now)
		out = append(out, after)
		then, err := sc.When.Next(next, after, a.loc)
		if err != nil || !then.After(next) {
			break
		}
		next = then
	}
	return out
}

var (
	// What formats a line of Markdown and is no word of it.
	sentenceMarks = regexp.MustCompile("\\*\\*|__|`|~~|<[^>]+>")
	sentenceStars = regexp.MustCompile(`(^|[\s(«"])[*_]([^*_]+)[*_]`)
	lineLead      = regexp.MustCompile(`^(?:>\s*|[-*+]\s+(?:\[[ xX]\]\s+)?|\d+[.)]\s+)+`)
	// One in bold is a title, but for a whole sentence, which ends in a full stop.
	boldLine = regexp.MustCompile(`^(?:\*\*|__)[^*_]*[^*_.](?:\*\*|__):?$`)
	ruleLine = regexp.MustCompile(`^(?:[-*_=]\s*){3,}$`)
)

// firstSentence is the first sentence an agent wrote in a report, without the titles before it nor its Markdown.
func firstSentence(text string) string {
	var said []string
	fenced := false
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
			line = ""
		}
		skip := line == "" || fenced || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "|") || strings.HasPrefix(line, "<!--") || boldLine.MatchString(line)
		if ruleLine.MatchString(line) {
			// A line of these under a text makes a title of it.
			said = nil
			continue
		}
		if skip || len(said) > 0 && lineLead.MatchString(line) {
			if len(said) > 0 {
				break
			}
			continue
		}
		said = append(said, lineLead.ReplaceAllString(line, ""))
	}
	all := strings.Join(said, " ")
	all = mdLink.ReplaceAllString(all, "$1")
	all = sentenceMarks.ReplaceAllString(all, "")
	all = strings.Join(strings.Fields(sentenceStars.ReplaceAllString(all, "$1$2")), " ")
	return cutAt(sentenceOf(all), saidMost)
}

// sentenceOf is the text up to where its first sentence ends: a stop with something after it that starts another, so that
// neither a number nor an abbreviation ends it.
func sentenceOf(text string) string {
	for i, r := range text {
		if !strings.ContainsRune(".!?…", r) {
			continue
		}
		end := i + utf8.RuneLen(r)
		rest, spaced := strings.CutPrefix(text[end:], " ")
		if next, _ := utf8.DecodeRuneInString(rest); rest == "" || spaced && !unicode.IsLower(next) {
			return text[:end]
		}
	}
	return text
}

// cutAt is text with at most n characters, cut between words.
func cutAt(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	cut := string([]rune(text)[:n])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}

// stoppedGuards is how many guards kamar stopped because they kept failing, of any project.
func (s *Server) stoppedGuards() (int, error) {
	alerts, err := s.Store.Alerts()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range alerts {
		if a.Kind != store.AlertGuard {
			continue
		}
		if g, err := s.Store.GetGuard(a.Ref); err == nil && g.On {
			n++
		}
	}
	return n, nil
}
