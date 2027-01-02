package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
	"github.com/17tayyy/kamar/internal/watch"
)

const (
	// historyRecent is how many days the numbers of the filters count, today with them.
	historyRecent = 14
	// historyMostHeads is the most days a calendar may ask for: the six weeks a month is in.
	historyMostHeads = 42
	// historyDays is how many days with something a request gives unless it says, and historyMostDays the most it may ask.
	historyDays     = 7
	historyMostDays = 31
)

// How something of the history ended, which is also the filter it is in. Those merged or done are only in the whole
// history, and those cancelled only in their filter.
const (
	historyProduction = mcp.ShippedProduction
	historyToRelease  = mcp.ShippedToRelease
	historyMerged     = mcp.ShippedMerged
	historyFailed     = endedFailed
	historyReport     = endedReport
	historyCancelled  = "cancelled"
	historyDone       = endedDone
)

// What a row of the history is.
const (
	// rowWork is a task of kamar's, and rowPull a pull request on its own, of a person or of a robot.
	rowWork = "work"
	rowPull = "pull"
	// rowBots are the pull requests of robots of a day, together, each a rowPull in Pulls.
	rowBots = "bots"
	rowPage = "page"
	// These happened, and are no work: a release, a review of someone else's pull request, a failure a guard ran again and
	// passed, any other time a guard went off and the brain gone through.
	rowRelease = "release"
	rowReview  = "review"
	rowFlaky   = "flaky"
	rowGuard   = "guard"
	rowBrain   = "brain"
)

// historyView is the history of kamar's app: what the last two weeks add up to and what is left of them, and the days with
// their rows, the latest first. One that asks for the days before another has the days alone.
type historyView struct {
	// Recent are the days of the last two weeks, the oldest first, and Counts the numbers of the filters in them.
	Recent []historyHead  `json:"recent,omitempty"`
	Counts *historyCounts `json:"counts,omitempty"`
	// Pulls is how many pull requests kamar keeps, of any day and those open too, which have a list of their own.
	Pulls int          `json:"pulls,omitempty"`
	Days  []historyDay `json:"days"`
	// Next is the day to ask for the ones before, when there are any.
	Next string `json:"next,omitempty"`
	// Releases take the place of the days when what waits for a release is asked for by repository: none, and not missing,
	// when nothing waits.
	Releases []historyRelease `json:"releases,omitzero"`
}

// historyCounts are how many rows each filter has in the last two weeks, and how many pull requests wait for a release,
// whenever they merged. AfterDeploy is how much is left to do once deployed in the repositories with nothing that waits, which
// that filter has too.
type historyCounts struct {
	Production  int `json:"production"`
	ToRelease   int `json:"to_release"`
	Failed      int `json:"failed"`
	Report      int `json:"report"`
	Cancelled   int `json:"cancelled"`
	AfterDeploy int `json:"after_deploy,omitempty"`
}

// historyHead is what a day adds up to, whatever filter is on: its works, how many went in alone and how many did not
// make it, and what they cost, when any says. Unpriced are the tasks among them whose cost is not known.
type historyHead struct {
	Day      string   `json:"day"`
	Works    int      `json:"works"`
	Alone    int      `json:"alone"`
	Failed   int      `json:"failed"`
	Cost     *float64 `json:"cost_usd,omitempty"`
	Unpriced int      `json:"unpriced,omitempty"`
	// Merged are its pull requests that went in, robots' apart, Reports what was reported, Reviews the pull requests of others
	// kamar reviewed and Versions the names of what was released, the last first. Things are all its rows.
	Merged   int      `json:"merged,omitempty"`
	Reports  int      `json:"reports,omitempty"`
	Reviews  int      `json:"reviews,omitempty"`
	Versions []string `json:"versions,omitempty"`
	Things   int      `json:"things,omitempty"`
	// Worked is how many seconds its agents worked, and Additions and Deletions the lines its works changed.
	Worked    int64 `json:"worked,omitempty"`
	Additions int   `json:"additions,omitempty"`
	Deletions int   `json:"deletions,omitempty"`
	// Projects are those of its works, the one with the most first.
	Projects []string `json:"projects,omitempty"`
	// About is what an agent wrote it was about, and Top the title of the work that took the most.
	About string `json:"about,omitempty"`
	Top   string `json:"top,omitempty"`
}

// historyDay is a day with its rows. Text is what an agent wrote of it, and Asks says the user can ask for it.
type historyDay struct {
	historyHead
	Text *historyText `json:"text,omitempty"`
	Asks bool         `json:"asks,omitempty"`
	Rows []historyRow `json:"rows"`
}

// historyRow is something that ended, or happened, in a day. Key tells it from any other.
type historyRow struct {
	boardCard
	Key  string `json:"key"`
	Type string `json:"type"`
	// Kind is how it ended; none for what only happened.
	Kind string    `json:"kind,omitempty"`
	At   time.Time `json:"at"`
	// Day is the one it ended in, only of what does not come under its day: what waits for a release.
	Day   string      `json:"day,omitempty"`
	State store.State `json:"state,omitempty"`
	// Why is why it did not make it, or was cancelled, and By who cancelled it, when known.
	Why     string      `json:"why,omitempty"`
	WhyCode reason.Code `json:"why_code,omitempty"`
	By      *store.Stop `json:"by,omitempty"`
	// AfterMerge says that its pull request went in, and what did not make it came after.
	AfterMerge bool `json:"after_merge,omitempty"`
	// Again is when the pull request of the same work, asked for again, went in.
	Again *time.Time `json:"again,omitempty"`
	// Alone says kamar merged it with nobody asking.
	Alone     bool     `json:"alone,omitempty"`
	Rounds    int      `json:"rounds,omitempty"`
	Additions int      `json:"additions,omitempty"`
	Deletions int      `json:"deletions,omitempty"`
	Worked    int64    `json:"worked,omitempty"`
	Cost      *float64 `json:"cost_usd,omitempty"`
	Pull      string   `json:"pull,omitempty"`
	URL       string   `json:"url,omitempty"`
	Author    string   `json:"author,omitempty"`
	// Mine says the user opened the pull request.
	Mine bool `json:"mine,omitempty"`
	// Bot says a robot opened the pull request.
	Bot bool `json:"bot,omitempty"`
	// Pulls are those of a row of robots.
	Pulls []historyRow `json:"pulls,omitempty"`
	// Page is the page an agent published, with its latest version, or the one that goes with a report, and Chat the
	// conversation of kamar's app it is of, from when the app had them.
	Page    string `json:"page,omitempty"`
	Version int    `json:"version,omitempty"`
	Chat    string `json:"chat,omitempty"`
	// Changes are how many pull requests a release carried, or how many notes changed as the brain was gone through.
	Changes int `json:"changes,omitempty"`
	// Guard is the one that ran a failure again or went off, Outcome what it did then and Detail what failed.
	Guard   string `json:"guard,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Detail  string `json:"detail,omitempty"`
	// Verdict is what the review of a pull request said of it, and Findings how many things it found.
	Verdict  string `json:"verdict,omitempty"`
	Findings int    `json:"findings,omitempty"`
	// Undone says the user undid what changed as the brain was gone through.
	Undone bool `json:"undone,omitempty"`
	// Shelves are what was done on each shelf of the brain, and Held why it did not go through all of it.
	Shelves []strange.ShelfKept `json:"shelves,omitempty"`
	Held    string              `json:"held,omitempty"`
	// Short is the title an agent gave it as it wrote of its day, and Schedule the name of the scheduled task it is of.
	Short    string `json:"short,omitempty"`
	Schedule string `json:"schedule,omitempty"`
	// Image is the first of its captures.
	Image *boardImage `json:"image,omitempty"`
	// text is that of its task, which its Gist comes from when its pull request has no summary, says what an agent wrote of
	// it, and paged the title of the page that goes with it.
	text, says, paged string
}

// historyAsk is what a request asks of the history: only the rows depend on Filter, Words and Repo.
type historyAsk struct {
	Project, Filter, Repo string
	Words                 []string
	// Day is the one asked for alone, and Before the one whose days before are asked for, as workdayOf gives them; zero
	// when not.
	Day, Before time.Time
	Days        int
	// ByRepo asks for what waits for a release by repository, in the place of its days.
	ByRepo bool
}

var errHistory = errors.New("the history cannot say that")

func readHistoryAsk(q url.Values) (historyAsk, error) {
	a := historyAsk{Project: q.Get("project"), Filter: q.Get("filter"), Repo: q.Get("repo"), Words: strings.Fields(strings.ToLower(q.Get("q"))), Days: historyDays}
	switch a.Filter {
	case "all":
		a.Filter = ""
	case "", historyProduction, historyToRelease, historyFailed, historyReport, historyCancelled:
	default:
		return a, fmt.Errorf("%w: no filter %q", errHistory, a.Filter)
	}
	switch by := q.Get("by"); {
	case by == "":
	case by == "repo" && a.Filter == historyToRelease:
		a.ByRepo = true
	default:
		return a, fmt.Errorf("%w: only what waits for a release goes by repository", errHistory)
	}
	for name, day := range map[string]*time.Time{"day": &a.Day, "before": &a.Before} {
		if v := q.Get(name); v != "" {
			at, err := time.Parse(time.DateOnly, v)
			if err != nil {
				return a, fmt.Errorf("%w: %s is a day such as 2026-01-31, not %q", errHistory, name, v)
			}
			*day = at
		}
	}
	if v := q.Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > historyMostDays {
			return a, fmt.Errorf("%w: days goes from 1 to %d, not %q", errHistory, historyMostDays, v)
		}
		a.Days = n
	}
	return a, nil
}

func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) {
	a, err := readHistoryAsk(r.URL.Query())
	var v historyView
	if err == nil {
		v, err = s.historyOf(r.Context(), a)
	}
	answerHistory(w, v, err)
}

func answerHistory(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, errNoProject), errors.Is(err, errHistory):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

// historyReads is what the rows of the history are made of.
type historyReads struct {
	*Server
	ctx     context.Context
	project string
	cfg     config.Config
	loc     *time.Location
	now     time.Time
	// projects are those of all of kamar's repositories, by their names in lower case.
	projects map[string]string
	shipping *mcp.Shipping
	// alone are the tasks whose pull request kamar merged with nobody asking.
	alone map[string]string
	// me is the user on GitHub, empty when kamar does not know.
	me string
	// These are read by more, for what is no work.
	pages  []store.Page
	guards map[string]string
	// schedules are the names of the scheduled tasks, by their ids.
	schedules map[string]string
	brain     []strange.LibrarianRun
}

func (s *Server) historyReads(ctx context.Context, project string, shipping *mcp.Shipping) (*historyReads, error) {
	h := &historyReads{Server: s, ctx: ctx, project: project, cfg: s.Config.Get(), now: s.now(), projects: map[string]string{}, shipping: shipping, guards: map[string]string{},
		schedules: map[string]string{}}
	h.loc = zoneOf(h.cfg)
	if project != "" && !slices.Contains(h.cfg.ProjectNames(), project) {
		return nil, fmt.Errorf("%w: %q", errNoProject, project)
	}
	for _, rp := range h.cfg.Repos {
		h.projects[strings.ToLower(s.Tools.RepoOf(ctx, rp.Source))] = rp.InProject()
	}
	var err error
	if h.alone, err = s.Store.FlagsWith(watch.MergedAlone); err != nil {
		return nil, err
	}
	if h.me, err = s.userLogin(); err != nil {
		return nil, err
	}
	return h, nil
}

// more reads what the history tells beyond the works.
func (h *historyReads) more() error {
	var err error
	if h.pages, err = h.Store.Pages(""); err != nil {
		return err
	}
	guards, err := h.Store.Guards()
	if err != nil {
		return err
	}
	for _, g := range guards {
		h.guards[g.ID] = g.Name
	}
	schedules, err := h.Store.Schedules()
	if err != nil {
		return err
	}
	for _, sc := range schedules {
		h.schedules[sc.ID] = sc.Name
	}
	h.brain = strange.LibrarianRuns(h.Store, time.Time{})
	return nil
}

// dateOf is the day at is of in loc, as a date alone: its midnight in UTC, where every day has one.
func dateOf(at time.Time, loc *time.Location) time.Time {
	y, m, d := at.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// startOf is when the day of a date starts in loc: at midnight, or as the clocks go forward where they skip it.
func startOf(date time.Time, loc *time.Location) time.Time {
	y, m, d := date.Date()
	at := time.Date(y, m, d, 0, 0, 0, 0, loc)
	if dateOf(at, loc).Before(date) {
		_, at = at.ZoneBounds()
	}
	return at
}

// workdayHour is when a day of work starts where the user is. What ends before it is of the night of the day before.
const workdayHour = 7

// workdayOf is the day of work at is of in loc, as dateOf gives a date. The history, the board, the inbox and the weeks of
// the performance page go by it; what goes by the calendar, such as the brain and the schedules, by dateOf.
func workdayOf(at time.Time, loc *time.Location) time.Time {
	date := dateOf(at, loc)
	if at.Before(workdayStart(date, loc)) {
		return date.AddDate(0, 0, -1)
	}
	return date
}

// workdayStart is when the day of work of a date starts in loc.
func workdayStart(date time.Time, loc *time.Location) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d, workdayHour, 0, 0, 0, loc)
}

func (s *Server) historyOf(ctx context.Context, a historyAsk) (historyView, error) {
	shipping, err := s.Tools.Shipping(ctx)
	if err != nil {
		return historyView{}, err
	}
	h, err := s.historyReads(ctx, a.Project, shipping)
	if err != nil {
		return historyView{}, err
	}
	if err := h.more(); err != nil {
		return historyView{}, err
	}
	v := historyView{Days: []historyDay{}}
	end := workdayOf(h.now, h.loc).AddDate(0, 0, 1)
	var recent []historyDay
	if a.Before.IsZero() {
		if recent, err = h.days(end.AddDate(0, 0, -historyRecent), end); err != nil {
			return v, err
		}
		left, err := h.afterDeploy()
		if err != nil {
			return v, err
		}
		v.Counts = h.counts(recent, left)
		for _, d := range slices.Backward(recent) {
			v.Recent = append(v.Recent, d.historyHead)
		}
		if v.Pulls, err = h.pulls(); err != nil {
			return v, err
		}
	}
	if a.ByRepo {
		waits, err := s.historyToRelease(ctx, a)
		v.Releases = waits.Repos
		return v, err
	}
	if !a.Day.IsZero() {
		days, err := h.days(a.Day, a.Day.AddDate(0, 0, 1))
		if err != nil {
			return v, err
		}
		for _, d := range days {
			d.Rows = a.pick(d.Rows)
			v.Days = append(v.Days, d)
		}
		return v, h.tellDays(v.Days)
	}
	first, err := h.first()
	if err != nil {
		return v, err
	}
	if !a.Before.IsZero() && a.Before.Before(end) {
		end = a.Before
	}
	if v.Days, v.Next, err = h.brought(a, recent, first, end); err != nil {
		return v, err
	}
	return v, h.tellDays(v.Days)
}

// pulls is how many pull requests the list of them has with no filter: an open one only if its repository is still kamar's.
func (h *historyReads) pulls() (n int, err error) {
	counts, err := h.Store.PullCounts()
	for _, c := range counts {
		project, ours := h.projects[strings.ToLower(c.Repo)]
		if h.project != "" && (!ours || !h.here(project)) {
			continue
		}
		if n += c.Ended; ours {
			n += c.Open
		}
	}
	return n, err
}

func (h *historyReads) tellDays(days []historyDay) error {
	var rows [][]historyRow
	for _, d := range days {
		rows = append(rows, d.Rows)
	}
	return h.tell(rows...)
}

// tell has each row say what it did, and what did not make it whether it was done again. It is only of the rows given to
// the user: it reads what their pull requests say.
func (h *historyReads) tell(lists ...[]historyRow) error {
	var refs []store.PullRef
	var reports []store.Task
	short := map[string]time.Time{}
	for _, rows := range lists {
		for _, r := range rows {
			if r.Type == rowWork && r.Kind == historyReport {
				reports = append(reports, store.Task{ID: r.Task, State: store.Done, ReportOnly: true, Finished: r.At})
			}
			if repo, n, ok := strings.Cut(r.Pull, "#"); ok {
				number, _ := strconv.Atoi(n)
				refs = append(refs, store.PullRef{Repo: repo, Number: number})
			}
			if r.Kind == historyFailed && r.Task != "" {
				short[r.Task] = r.At
			}
		}
	}
	said, err := h.Store.PullsSay(refs)
	if err != nil {
		return err
	}
	again, err := h.again(short)
	if err != nil {
		return err
	}
	reported, err := h.saidIn(reports)
	if err != nil {
		return err
	}
	says, all := map[*historyRow]*saying{}, map[*saying]bool{}
	for _, rows := range lists {
		for i := range rows {
			r := &rows[i]
			if at, ok := again[r.Task]; ok && r.Kind == historyFailed {
				r.Again = &at
			}
			if r.Type == rowWork {
				r.Image = h.image(r.Task, r.Rounds)
			}
			of := said[r.Pull]
			switch {
			case r.Type == rowReview:
				// It says what its review did.
			case r.Kind == historyFailed && r.Why != "":
				// Why is what matters.
			case r.says != "":
				r.Gist = r.says
			case r.Kind == historyReport && reported[r.Task] != "":
				r.Gist = shorten(reported[r.Task], gistMost)
			case of.Summary != "":
				r.Gist = h.texts.of(of.Summary, false).gist(true, nil)
			case r.text != "":
				says[r] = h.texts.of(r.text, true)
			case of.Body != "":
				says[r] = h.texts.of(openingOf(of.Body), false)
			}
			if s := says[r]; s != nil {
				all[s] = true
			}
		}
	}
	but := shared(all)
	for r, s := range says {
		r.Gist = s.gist(true, but)
	}
	return nil
}

// again is when the work of each of the tasks of short, by when they did not make it, went in, asked for again; one that
// never did is not in it.
func (h *historyReads) again(short map[string]time.Time) (map[string]time.Time, error) {
	if len(short) == 0 {
		return nil, nil
	}
	after, err := h.Store.TasksAgain(slices.Collect(maps.Keys(short)))
	if err != nil {
		return nil, err
	}
	var later []string
	for _, of := range after {
		later = append(later, of...)
	}
	tasks, err := h.Store.TasksNamed(later)
	if err != nil {
		return nil, err
	}
	rows, _, err := h.works(tasks, nil)
	if err != nil {
		return nil, err
	}
	in := map[string]time.Time{}
	for _, r := range rows {
		switch r.Kind {
		case historyProduction, historyToRelease, historyMerged:
			in[r.Task] = r.At
		}
	}
	out := map[string]time.Time{}
	for id, of := range after {
		for _, l := range of {
			if at, ok := in[l]; ok && at.After(short[id]) && (out[id].IsZero() || at.Before(out[id])) {
				out[id] = at
			}
		}
	}
	return out, nil
}

// brought are the days a request asks for, before the date end and since first, and the one to ask for more from when there
// are any. recent are those of the last two weeks, when they were read.
func (h *historyReads) brought(a historyAsk, recent []historyDay, first, end time.Time) (out []historyDay, next string, err error) {
	out = []historyDay{}
	for ; workdayStart(end, h.loc).After(first); end = end.AddDate(0, 0, -historyRecent) {
		days := recent
		if recent = nil; days == nil {
			if days, err = h.days(end.AddDate(0, 0, -historyRecent), end); err != nil {
				return nil, "", err
			}
		}
		for _, d := range days {
			if d.Rows = a.pick(d.Rows); len(d.Rows) == 0 {
				continue
			}
			if len(out) == a.Days {
				return out, out[a.Days-1].Day, nil
			}
			out = append(out, d)
		}
	}
	return out, "", nil
}

// firstStart is when a task first started, or its last start when kamar did not keep the first.
func firstStart(t store.Task) time.Time {
	if t.FirstStarted.IsZero() {
		return t.Started
	}
	return t.FirstStarted
}

// first is when the first thing the history tells ended.
func (h *historyReads) first() (time.Time, error) {
	first, err := h.Store.HistoryFrom()
	for _, r := range h.brain {
		if first.IsZero() || r.At.Before(first) {
			first = r.At
		}
	}
	if first.IsZero() {
		first = h.now
	}
	return first, err
}

// days are the days from the date from until the date to, each of them, the latest first, with all their rows, those
// cancelled too.
func (h *historyReads) days(from, to time.Time) ([]historyDay, error) {
	rows, err := h.rows(workdayStart(from, h.loc), workdayStart(to, h.loc))
	if err != nil {
		return nil, err
	}
	texts, err := h.dayTexts(from, to)
	if err != nil {
		return nil, err
	}
	var out []historyDay
	at := map[string]int{}
	for d := to.AddDate(0, 0, -1); !d.Before(from); d = d.AddDate(0, 0, -1) {
		day := d.Format(time.DateOnly)
		at[day] = len(out)
		out = append(out, historyDay{historyHead: historyHead{Day: day}, Rows: []historyRow{}})
	}
	for _, r := range rows {
		d := &out[at[workdayOf(r.At, h.loc).Format(time.DateOnly)]]
		d.Rows = append(d.Rows, r)
	}
	for i := range out {
		d := &out[i]
		topics := h.say(d.Day, d.Rows, texts)
		d.Rows = h.together(d.Day, withPages(d.Rows))
		slices.SortStableFunc(d.Rows, latestRow)
		d.add(d.Rows)
		h.written(d, texts[d.Day], topics)
	}
	return out, nil
}

func latestRow(x, y historyRow) int {
	if n := y.At.Compare(x.At); n != 0 {
		return n
	}
	return strings.Compare(x.Key, y.Key)
}

// add counts the rows of a day in its header.
func (d *historyHead) add(rows []historyRow) {
	works, most := map[string]int{}, int64(-1)
	for _, r := range rows {
		if r.Kind != historyCancelled {
			d.Things++
		}
		switch r.Type {
		case rowRelease:
			d.Versions = append(d.Versions, r.Title)
		case rowReview:
			d.Reviews++
		case rowPage:
			d.Reports++
		}
		if !r.isWork() {
			continue
		}
		d.Works++
		d.Worked, d.Additions, d.Deletions = d.Worked+r.Worked, d.Additions+r.Additions, d.Deletions+r.Deletions
		switch r.Kind {
		case historyProduction, historyToRelease, historyMerged:
			d.Merged++
		case historyReport:
			d.Reports++
		}
		if works[r.Project]++; works[r.Project] == 1 {
			d.Projects = append(d.Projects, r.Project)
		}
		// What took no agent is weighed by its lines, under all that did.
		if took := r.Worked << 24; max(took, int64(r.Additions+r.Deletions)) > most {
			most, d.Top = max(took, int64(r.Additions+r.Deletions)), r.titled()
		}
		if r.Alone {
			d.Alone++
		}
		if r.Kind == historyFailed {
			d.Failed++
		}
		if r.Type == rowWork && r.Cost == nil {
			d.Unpriced++
		}
		if r.Cost != nil {
			sum := *r.Cost
			if d.Cost != nil {
				sum += *d.Cost
			}
			d.Cost = &sum
		}
	}
	slices.SortStableFunc(d.Projects, func(x, y string) int { return works[y] - works[x] })
}

// titled is the title of a row: the one an agent gave it, or else the one it has.
func (r historyRow) titled() string {
	if r.Short != "" {
		return r.Short
	}
	return r.name()
}

// isWork says whether a row counts as a work: a task, or a pull request of a person with none, that nobody cancelled.
func (r historyRow) isWork() bool {
	return (r.Type == rowWork || r.Type == rowPull && !r.Bot) && r.Kind != historyCancelled
}

// withPages has each report of rows carry the page its task published, for one that has both to be one thing. Any other
// page of it goes on its own.
func withPages(rows []historyRow) []historyRow {
	pages := map[string]historyRow{}
	for _, r := range rows {
		if _, ok := pages[r.Task]; r.Type == rowPage && r.Task != "" && !ok {
			pages[r.Task] = r
		}
	}
	taken := map[string]bool{}
	for i := range rows {
		if p, ok := pages[rows[i].Task]; ok && rows[i].Type == rowWork && rows[i].Kind == historyReport {
			rows[i].Page, rows[i].paged, taken[p.Key] = p.Page, p.Title, true
		}
	}
	return slices.DeleteFunc(rows, func(r historyRow) bool { return taken[r.Key] })
}

// together puts the pull requests of robots of each project in one row, apart from those closed with no merge. of is what
// the rows are of, such as their day, for its key.
func (h *historyReads) together(of string, rows []historyRow) []historyRow {
	out, robots := []historyRow{}, []historyRow{}
	for _, r := range rows {
		if !r.Bot {
			out = append(out, r)
			continue
		}
		key := "bots:" + of + ":" + r.Project
		if r.Kind == historyCancelled {
			key = "bots-closed:" + of + ":" + r.Project
		}
		i := slices.IndexFunc(robots, func(b historyRow) bool { return b.Key == key })
		if i < 0 {
			i, robots = len(robots), append(robots, historyRow{Key: key, Type: rowBots})
		}
		robots[i].Pulls = append(robots[i].Pulls, r)
	}
	for _, b := range robots {
		out = append(out, b.summed())
	}
	return out
}

// summed has a row of robots say what its pull requests do: what all share, how far the one that got least did, and when
// the last of them ended.
func (r historyRow) summed() historyRow {
	slices.SortStableFunc(r.Pulls, latestRow)
	first := r.Pulls[0]
	r.At, r.Day, r.Repo, r.Project, r.Author, r.Kind, r.Additions, r.Deletions = first.At, first.Day, first.Repo, first.Project, first.Author, first.Kind, 0, 0
	for _, p := range r.Pulls {
		r.Additions, r.Deletions = r.Additions+p.Additions, r.Deletions+p.Deletions
		if p.Repo != r.Repo {
			r.Repo = ""
		}
		if p.Author != r.Author {
			r.Author = ""
		}
		if p.Kind == historyToRelease || p.Kind == historyMerged && r.Kind == historyProduction {
			r.Kind = p.Kind
		}
	}
	return r
}

// pick are the rows a request asks for; of the pull requests of robots, those it does.
func (a historyAsk) pick(rows []historyRow) []historyRow {
	out := []historyRow{}
	for _, r := range rows {
		if r.Type == rowBots {
			if r.Pulls = slices.DeleteFunc(slices.Clone(r.Pulls), func(p historyRow) bool { return !a.wants(p) }); len(r.Pulls) > 0 {
				out = append(out, r.summed())
			}
		} else if a.wants(r) {
			out = append(out, r)
		}
	}
	return out
}

func (a historyAsk) wants(r historyRow) bool {
	if a.Filter == "" && r.Kind == historyCancelled || a.Filter != "" && r.Kind != a.Filter || a.Repo != "" && !strings.EqualFold(r.Repo, a.Repo) {
		return false
	}
	return a.said(r.Title, r.Short, r.Schedule, r.paged, r.Repo, r.Project, r.Issue, r.Pull, r.Author, r.Task, r.Why, r.Guard, r.Detail)
}

// said says whether every word asked for is in one of texts.
func (a historyAsk) said(texts ...string) bool {
	said := strings.ToLower(strings.Join(texts, "\n"))
	return !slices.ContainsFunc(a.Words, func(w string) bool { return !strings.Contains(said, w) })
}

// afterDeploy is how much is left to do once deployed of what merged in each repository, by its name in lower case.
func (h *historyReads) afterDeploy() (map[string]int, error) {
	all, err := h.Store.AfterDeploys("")
	left := map[string]int{}
	for _, d := range all {
		left[strings.ToLower(d.Repo)]++
	}
	return left, err
}

func (h *historyReads) counts(days []historyDay, left map[string]int) *historyCounts {
	c := &historyCounts{}
	for filter, n := range map[string]*int{historyProduction: &c.Production, historyFailed: &c.Failed, historyReport: &c.Report, historyCancelled: &c.Cancelled} {
		for _, d := range days {
			*n += len(historyAsk{Filter: filter}.pick(d.Rows))
		}
	}
	for name, project := range h.projects {
		if h.project == "" || project == h.project {
			if n := len(h.shipping.Next(name)); n > 0 {
				c.ToRelease += n
			} else {
				c.AfterDeploy += left[name]
			}
		}
	}
	return c
}

// here says whether what is of a project is in the history asked for.
func (h *historyReads) here(project string) bool { return h.project == "" || project == h.project }

// rows are what ended or happened from from until to, each pull request of robots apart.
func (h *historyReads) rows(from, to time.Time) ([]historyRow, error) {
	ended, err := h.ended(from, to)
	if err != nil {
		return nil, err
	}
	pages, err := h.published(from, to)
	if err != nil {
		return nil, err
	}
	reviews, err := h.reviewed(from, to)
	if err != nil {
		return nil, err
	}
	happened, err := h.happened(from, to)
	if err != nil {
		return nil, err
	}
	return h.within(from, to, slices.Concat(ended, pages, reviews, happened)), nil
}

// within are the rows from from until to of the project asked for.
func (h *historyReads) within(from, to time.Time, rows []historyRow) []historyRow {
	return slices.DeleteFunc(rows, func(r historyRow) bool { return r.At.Before(from) || !r.At.Before(to) || !h.here(r.Project) })
}

// ended are the tasks and the pull requests that ended from from until to.
func (h *historyReads) ended(from, to time.Time) ([]historyRow, error) {
	pulls, err := h.Store.PullsEnded(from, to)
	if err != nil {
		return nil, err
	}
	var ids, urls []string
	for _, p := range pulls {
		if p.TaskID != "" {
			ids = append(ids, p.TaskID)
		}
		urls = append(urls, p.Pull.URL)
	}
	tasks, err := h.Store.TasksEnded(from, to, ids, slices.DeleteFunc(urls, func(u string) bool { return u == "" }))
	if err != nil {
		return nil, err
	}
	works, other, err := h.works(tasks, pulls)
	if err != nil {
		return nil, err
	}
	return h.within(from, to, append(works, other...)), nil
}

// works are the rows of tasks, and those of the pull requests of pulls that are of none of them. Which pull request a
// task goes by never depends on the days asked for.
func (h *historyReads) works(tasks []store.Task, pulls []store.Pull) (works, other []historyRow, err error) {
	paired, err := h.pairs(tasks, nil)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	// taken are the pull requests a task goes by, and known the tasks there are.
	taken, known := map[string]bool{}, map[string]bool{}
	for _, t := range tasks {
		ids, known[t.ID] = append(ids, t.ID), true
	}
	costs, err := h.Store.Costs(ids)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range paired {
		if p.followed {
			taken[pullKeyOf(p.pull.Repo, p.pull.Pull.Number)] = true
		}
		if r, ends := h.work(p); ends {
			if usd, ok := costs[p.task.ID]; ok {
				r.Cost = &usd
			}
			works = append(works, r)
		}
	}
	for _, p := range pulls {
		// One of a task is told with it, once it ends, even when the task goes by another.
		if taken[pullKeyOf(p.Repo, p.Pull.Number)] || known[p.TaskID] {
			continue
		}
		if project, ok := h.projects[strings.ToLower(p.Repo)]; ok {
			other = append(other, h.pullRow(p, project))
		}
	}
	return works, other, nil
}

// paired is a task with the pull request it goes by, when kamar follows it, and whether it went in with that.
type paired struct {
	task     store.Task
	pull     store.Pull
	followed bool
	in       bool
}

// endedAfter says whether what did not work out came after its pull request went in: its row says so.
func (p paired) endedAfter() bool { return p.followed && !p.in && p.pull.Pull.Merged != nil }

// pairs are tasks with their pull requests, as the user left those kamar has not read since from GitHub. known are some
// read already, by pullKeyOf: a task that goes by one of them is not looked for again.
func (h *historyReads) pairs(tasks []store.Task, known map[string]store.Pull) ([]paired, error) {
	var ids []string
	var refs []store.PullRef
	own, byKey, byTask := map[string]string{}, map[string]store.Pull{}, map[string][]store.Pull{}
	for _, t := range tasks {
		if name, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0]); ok && t.PRNumber != 0 {
			key := pullKeyOf(name.String(), t.PRNumber)
			own[t.ID] = key
			if p, ok := known[key]; ok && inOrOpen(p) {
				byKey[key] = p
				continue
			}
			refs = append(refs, store.PullRef{Repo: name.String(), Number: t.PRNumber})
		}
		ids = append(ids, t.ID)
	}
	named, err := h.Store.PullsNamed(refs)
	if err != nil {
		return nil, err
	}
	came, err := h.Store.PullsOfTasks(ids)
	if err != nil {
		return nil, err
	}
	for _, p := range h.allSettled(named) {
		byKey[pullKeyOf(p.Repo, p.Pull.Number)] = p
	}
	for _, p := range h.allSettled(came) {
		byTask[p.TaskID] = append(byTask[p.TaskID], p)
	}
	out := make([]paired, len(tasks))
	for i, t := range tasks {
		p, ok := pullOfTask(byKey, own[t.ID], byTask[t.ID])
		out[i] = paired{task: t, pull: p, followed: ok}
	}
	return out, h.markIn(out)
}

// markIn says of each task whether it went in with its pull request.
func (s *Server) markIn(tasks []paired) error {
	var ids []string
	for _, p := range tasks {
		if watch.ShortAfter(p.task, p.pull) {
			ids = append(ids, p.task.ID)
		}
	}
	asked, err := s.Store.AskedLast(ids)
	for i, p := range tasks {
		tasks[i].in = watch.WentIn(p.task, p.pull, asked[p.task.ID])
	}
	return err
}

// pairOf is a task with p, the pull request it goes by.
func (s *Server) pairOf(t store.Task, p store.Pull) (paired, error) {
	of := []paired{{task: t, pull: p, followed: true}}
	err := s.markIn(of)
	return of[0], err
}

// inOrOpen says whether a pull request went in or may still.
func inOrOpen(p store.Pull) bool { return p.Pull.Merged != nil || p.Pull.Open() }

// pullOfTask is the pull request a task goes by: its own, unless that closed and another of the task's went in.
func pullOfTask(byKey map[string]store.Pull, own string, came []store.Pull) (store.Pull, bool) {
	p, ok := byKey[own]
	if ok && inOrOpen(p) {
		return p, true
	}
	for _, c := range came {
		if c.Pull.Merged != nil && (p.Pull.Merged == nil || c.Pull.Merged.After(*p.Pull.Merged)) {
			p, ok = c, true
		}
	}
	if !ok && own == "" && len(came) > 0 {
		return came[len(came)-1], true
	}
	return p, ok
}

// work is the row of a task, by its pull request when kamar follows it, and whether it ended.
func (h *historyReads) work(of paired) (historyRow, bool) {
	t, p, followed := of.task, of.pull, of.followed
	name := h.Tools.RepoOf(h.ctx, t.Source)
	project, ours := h.projects[strings.ToLower(name)]
	out := outlineOf(t)
	r := historyRow{Key: "task:" + t.ID, Type: rowWork, State: t.State, At: t.Finished, Rounds: len(out.Rounds), Worked: int64(t.Worked / time.Second),
		boardCard: boardCard{Task: t.ID, Title: firstLine(t.Text, 120), Repo: name, Project: project, Issue: t.IssueRef(), Machine: machineOf(t)}, Schedule: h.schedules[t.Schedule], text: t.Text}
	r.Additions, r.Deletions = linesOf(out, p)
	if t.PRNumber != 0 {
		r.URL = t.PRURL
		if at, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0]); ok {
			r.Pull = pullKeyOf(at.String(), t.PRNumber)
		}
	}
	if followed {
		r.Pull, r.URL = pullKeyOf(p.Repo, p.Pull.Number), p.Pull.URL
	}
	merged := followed && p.Pull.Merged != nil
	if merged {
		r.At, r.Alone = *p.Pull.Merged, h.alone[t.ID] != ""
	}
	byKamar := t.Stopped != nil && t.Stopped.By == store.StopByKamar
	switch t.State {
	case store.Failed, store.NotDone, store.NeedsHuman:
		if of.in {
			r.Kind = h.shipping.Of(p)
			return r, true
		}
		// One the user asked more of after its pull request merged is told by that last end.
		r.Kind, r.At, r.Alone, r.AfterMerge = historyFailed, t.Finished, false, of.endedAfter()
	case store.Cancelled:
		switch {
		case merged:
			r.Kind = h.shipping.Of(p)
		case byKamar:
			r.Kind = historyFailed
		default:
			r.Kind, r.By = historyCancelled, t.Stopped
			if t.Stopped != nil {
				r.Why = t.Stopped.Reason
			}
			return r, true
		}
	case store.Done:
		switch {
		case merged:
			r.Kind = h.shipping.Of(p)
		case followed && p.Pull.Open(), t.Publishing, !followed && t.PRNumber != 0 && ours:
			// Its pull request is open, or was just opened and kamar has not read it yet.
			return r, false
		case followed:
			r.Kind = historyCancelled
		case t.ReportOnly:
			r.Kind = historyReport
		case h.Tools.Lacks(t) != "":
			r.Kind = historyFailed
		default:
			r.Kind = historyDone
		}
	default:
		return r, false
	}
	if r.Why = t.Error; r.Why == "" && r.Kind == historyFailed {
		r.Why = out.Why
	}
	r.WhyCode = reason.CodeOf(r.Why)
	return r, true
}

// machineOf is the computer a task ran on, or the one it was for when it never ran.
func machineOf(t store.Task) string {
	if t.RanOn != "" {
		return t.RanOn
	}
	return store.MachineKey(t.Machine)
}

// linesOf are the lines a task changed, as its report says, or else its pull request.
func linesOf(r factory.Report, p store.Pull) (additions, deletions int) {
	for _, c := range r.Changes {
		additions, deletions = additions+c.Additions, deletions+c.Deletions
	}
	if additions+deletions > 0 {
		return additions, deletions
	}
	for _, f := range p.Files {
		additions, deletions = additions+f.Additions, deletions+f.Deletions
	}
	return additions, deletions
}

// pullRow is the row of a pull request on its own.
func (h *historyReads) pullRow(p store.Pull, project string) historyRow {
	key := pullKeyOf(p.Repo, p.Pull.Number)
	r := historyRow{Key: "pull:" + key, Type: rowPull, Kind: historyCancelled, At: p.Pull.Updated, Pull: key, URL: p.Pull.URL, Author: p.Pull.Author, Bot: isBot(p.Pull.Author),
		boardCard: boardCard{Title: p.Pull.Title, Repo: p.Repo, Project: project}}
	r.Mine = h.me != "" && strings.EqualFold(p.Pull.Author, h.me)
	r.Additions, r.Deletions = linesOf(factory.Report{}, p)
	if p.Pull.Merged != nil {
		r.Kind, r.At = h.shipping.Of(p), *p.Pull.Merged
	} else if p.Pull.Closed != nil {
		r.At = *p.Pull.Closed
	}
	return r
}

// isBot says whether who opened a pull request is a robot: GitHub ends the names of its apps so.
func isBot(author string) bool {
	return strings.HasSuffix(author, "[bot]") || slices.Contains([]string{"dependabot", "renovate", "renovate-bot"}, strings.ToLower(author))
}

// published are the pages the agents published, each by its latest version.
func (h *historyReads) published(from, to time.Time) ([]historyRow, error) {
	var pages []store.Page
	var ids []string
	for _, p := range h.pages {
		if p.Version > 0 && !p.Updated.Before(from) && p.Updated.Before(to) {
			pages, ids = append(pages, p), append(ids, p.Task)
		}
	}
	if len(pages) == 0 {
		return nil, nil
	}
	tasks, err := h.Store.TasksNamed(ids)
	if err != nil {
		return nil, err
	}
	sources := map[string]string{}
	for _, t := range tasks {
		sources[t.ID] = t.Source
	}
	var out []historyRow
	for _, p := range pages {
		source := sources[p.Task]
		if _, repo, err := h.Store.PageChat(p); err == nil && repo != "" {
			source = repo
		}
		r := historyRow{Key: "page:" + p.ID, Type: rowPage, Kind: historyReport, At: p.Updated, Page: p.ID, Version: p.Version, Chat: p.Chat,
			boardCard: boardCard{Task: p.Task, Title: p.Title}}
		if source != "" {
			r.Repo = h.Tools.RepoOf(h.ctx, source)
			r.Project = h.projects[strings.ToLower(r.Repo)]
		}
		out = append(out, r)
	}
	return out, nil
}

// mergeRelease is the name kamar gives each merge into the branch a repository publishes from.
var mergeRelease = regexp.MustCompile(`^#\d+$`)

// happened is what happened that is no work.
func (h *historyReads) happened(from, to time.Time) ([]historyRow, error) {
	var out []historyRow
	for _, r := range h.shipping.Releases {
		project, ours := h.projects[strings.ToLower(r.Repo)]
		if !ours || mergeRelease.MatchString(r.Name) || r.At.Before(from) || !r.At.Before(to) {
			continue
		}
		out = append(out, historyRow{Key: "release:" + r.Repo + "@" + r.Name, Type: rowRelease, At: r.At, Changes: len(r.Pulls),
			boardCard: boardCard{Title: r.Name, Repo: r.Repo, Project: project}})
	}
	runs, err := h.Store.GuardRunsSince(from)
	if err != nil {
		return nil, err
	}
	for _, g := range runs {
		project, ours := h.projects[strings.ToLower(g.Repo)]
		kind := rowGuard
		if g.Outcome == store.GuardFlaky {
			kind = rowFlaky
		}
		// One that joined another, or waits for its turn, is told by that one.
		if !ours || g.Outcome == store.GuardAdded || g.Outcome == store.GuardWaiting {
			continue
		}
		out = append(out, historyRow{Key: fmt.Sprintf("guard:%d", g.Seq), Type: kind, At: g.At, Guard: h.guards[g.Guard], Outcome: g.Outcome, Detail: g.Detail, URL: g.URL,
			boardCard: boardCard{Title: g.Subject, Repo: g.Repo, Project: project}})
	}
	for _, b := range h.brain {
		notes, changed := map[string]bool{}, false
		for _, k := range b.Shelves {
			of, any := k.Changed()
			changed = changed || any
			for _, n := range of {
				notes[k.Shelf+"/"+n] = true
			}
		}
		if changed {
			out = append(out, historyRow{Key: "brain:" + b.At.UTC().Format(time.RFC3339Nano), Type: rowBrain, At: b.At, Changes: len(notes), Undone: !b.Undone.IsZero(), Shelves: b.Shelves, Held: b.Held})
		}
	}
	return out, nil
}

// historyRelease is what waits for the next release of a repository.
type historyRelease struct {
	Repo    string `json:"repo"`
	Project string `json:"project"`
	// After is its latest release, if it has any, and Since when the first of its pull requests that wait merged, none when
	// what it has is only left to do.
	After   string     `json:"after"`
	AfterAt *time.Time `json:"after_at"`
	Since   *time.Time `json:"since"`
	// Todo is what is left to do on deploying it, and once deployed, of what went in before it too.
	Todo []mcp.LeftToDo `json:"todo"`
	Rows []historyRow   `json:"rows"`
}

// longestFirst puts what waits since x before what waits since y when it waits longer, and what does not wait last.
func longestFirst(x, y *time.Time) int {
	switch {
	case x != nil && y != nil:
		return x.Compare(*y)
	case x != nil:
		return -1
	case y != nil:
		return 1
	}
	return 0
}

// historyCalendar is what the days of a calendar add up to, those with something, the oldest first. First is the day of the
// first thing the history tells.
type historyCalendar struct {
	First string        `json:"first"`
	Days  []historyHead `json:"days"`
}

func (s *Server) getHistoryCalendar(w http.ResponseWriter, r *http.Request) {
	v, err := s.historyCalendar(r.Context(), r.URL.Query())
	answerHistory(w, v, err)
}

// historyCalendar is the calendar from the day from to the day to, both in it.
func (s *Server) historyCalendar(ctx context.Context, q url.Values) (historyCalendar, error) {
	v := historyCalendar{Days: []historyHead{}}
	from, err := time.Parse(time.DateOnly, q.Get("from"))
	if err != nil {
		return v, fmt.Errorf("%w: from is a day such as 2026-01-31, not %q", errHistory, q.Get("from"))
	}
	to, err := time.Parse(time.DateOnly, q.Get("to"))
	if err != nil {
		return v, fmt.Errorf("%w: to is a day such as 2026-01-31, not %q", errHistory, q.Get("to"))
	}
	if to.Before(from) || to.After(from.AddDate(0, 0, historyMostHeads-1)) {
		return v, fmt.Errorf("%w: a calendar has from 1 to %d days", errHistory, historyMostHeads)
	}
	shipping, err := s.Tools.Shipping(ctx)
	if err != nil {
		return v, err
	}
	h, err := s.historyReads(ctx, q.Get("project"), shipping)
	if err != nil {
		return v, err
	}
	if err := h.more(); err != nil {
		return v, err
	}
	first, err := h.first()
	if err != nil {
		return v, err
	}
	v.First = workdayOf(first, h.loc).Format(time.DateOnly)
	end := to.AddDate(0, 0, 1)
	if tomorrow := workdayOf(h.now, h.loc).AddDate(0, 0, 1); end.After(tomorrow) {
		end = tomorrow
	}
	days, err := h.days(from, end)
	if err != nil {
		return v, err
	}
	for _, d := range slices.Backward(days) {
		if d.Things > 0 {
			v.Days = append(v.Days, d.historyHead)
		}
	}
	return v, nil
}

// historyToReleaseView is what waits for a release, by repository, the one that waits the longest first, and after them
// those with only something left to do of what is out already. Count is how many pull requests wait, the number the
// history gives of the filter.
type historyToReleaseView struct {
	Count int              `json:"count"`
	Repos []historyRelease `json:"repos"`
}

func (s *Server) getHistoryToRelease(w http.ResponseWriter, r *http.Request) {
	var v historyToReleaseView
	a, err := readHistoryAsk(r.URL.Query())
	if err == nil {
		v, err = s.historyToRelease(r.Context(), a)
	}
	answerHistory(w, v, err)
}

func (s *Server) historyToRelease(ctx context.Context, a historyAsk) (historyToReleaseView, error) {
	v := historyToReleaseView{Repos: []historyRelease{}}
	shipping, err := s.Tools.Shipping(ctx)
	if err != nil {
		return v, err
	}
	h, err := s.historyReads(ctx, a.Project, shipping)
	if err != nil {
		return v, err
	}
	for _, rp := range h.cfg.Repos {
		name := s.Tools.RepoOf(ctx, rp.Source)
		next := shipping.Next(name)
		if !h.here(rp.InProject()) {
			continue
		}
		v.Count += len(next)
		if a.Repo != "" && !strings.EqualFold(a.Repo, name) {
			continue
		}
		left, err := s.Tools.LeftAfterDeploy(name)
		if err != nil {
			return v, err
		}
		left = slices.DeleteFunc(left, func(l mcp.LeftToDo) bool {
			return !a.said(l.What, name, rp.InProject())
		})
		alone := func() {
			// Nothing of it waits for a release, or it has none: what is left to do of what went in stays all the same.
			if len(left) > 0 {
				one := historyRelease{Repo: name, Project: rp.InProject(), Todo: left, Rows: []historyRow{}}
				if i := slices.IndexFunc(shipping.Releases, func(r store.Release) bool { return strings.EqualFold(r.Repo, name) }); i >= 0 {
					one.After, one.AfterAt = shipping.Releases[i].Name, &shipping.Releases[i].At
				}
				v.Repos = append(v.Repos, one)
			}
		}
		if len(next) == 0 {
			alone()
			continue
		}
		digests, err := s.Tools.ReleaseDigests(ctx, rp.Source)
		if err != nil {
			return v, err
		}
		if len(digests) == 0 {
			return v, fmt.Errorf("the next release of %s could not be read", name)
		}
		d := digests[0]
		one := historyRelease{Repo: name, Project: rp.InProject(), After: d.After, AfterAt: d.AfterAt, Since: next[len(next)-1].Pull.Merged, Todo: d.Left}
		rows, err := h.waiting(next)
		if err != nil {
			return v, err
		}
		a.Filter = historyToRelease
		if one.Rows = slices.DeleteFunc(rows, func(r historyRow) bool { return !a.wants(r) }); len(one.Rows) > 0 {
			if err := h.tell(one.Rows); err != nil {
				return v, err
			}
			one.Rows = h.together(name, one.Rows)
			v.Repos = append(v.Repos, one)
		} else {
			alone()
		}
	}
	slices.SortStableFunc(v.Repos, func(x, y historyRelease) int { return longestFirst(x.Since, y.Since) })
	return v, nil
}

// waiting are the rows of the pull requests that wait for a release, in their order: that of its task for the one the
// task goes by, and its own, which names the task when it has one, for any other.
func (h *historyReads) waiting(next []store.Pull) ([]historyRow, error) {
	var ids, urls []string
	for _, p := range next {
		if p.TaskID != "" {
			ids = append(ids, p.TaskID)
		}
		if p.Pull.URL != "" {
			urls = append(urls, p.Pull.URL)
		}
	}
	tasks, err := h.Store.TasksEnded(time.Time{}, time.Time{}, ids, urls)
	if err != nil {
		return nil, err
	}
	works, _, err := h.works(tasks, nil)
	if err != nil {
		return nil, err
	}
	// of has the task of a pull request, by the id it came with and by its address.
	of := map[string]string{}
	for _, t := range tasks {
		of[t.ID], of[t.PRURL] = t.ID, t.ID
	}
	delete(of, "")
	byPull := map[string]historyRow{}
	for _, r := range works {
		if r.Kind == historyToRelease {
			byPull[r.Pull] = r
		}
	}
	var out []historyRow
	for _, p := range next {
		r, ok := byPull[pullKeyOf(p.Repo, p.Pull.Number)]
		if !ok {
			r = h.pullRow(p, h.projects[strings.ToLower(p.Repo)])
			if r.Task = of[p.TaskID]; r.Task == "" {
				r.Task = of[p.Pull.URL]
			}
		}
		r.Day = workdayOf(r.At, h.loc).Format(time.DateOnly)
		out = append(out, r)
	}
	return out, nil
}
