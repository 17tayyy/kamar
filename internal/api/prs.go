package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// prsView are all the pull requests kamar keeps, for the history of kamar's app: the open ones, and the others by the day
// they merged or closed.
type prsView struct {
	Today string `json:"today"`
	// Counts are how many pass the filter, whatever state is asked for.
	Counts prCounts `json:"counts"`
	// Open are those opened last first, and those of robots at the end.
	Open []prRow `json:"open"`
	// Days are whole, the latest first, and More says there are others before them.
	Days []prDay `json:"days"`
	More bool    `json:"more,omitempty"`
	// Repos and Authors are those of every pull request kamar keeps, to filter by.
	Repos   []string `json:"repos"`
	Authors []string `json:"authors"`
}

type prCounts struct {
	Open   int `json:"open"`
	Merged int `json:"merged"`
	Closed int `json:"closed"`
}

type prDay struct {
	Day  string  `json:"day"`
	Rows []prRow `json:"rows"`
}

// prRow is what a pull request says in a line.
type prRow struct {
	Pull   string `json:"pull"`
	Number int    `json:"number"`
	Task   string `json:"task,omitempty"`
	Title  string `json:"title"`
	// Short is the title an agent gave it as it wrote of its day.
	Short     string `json:"short,omitempty"`
	Repo      string `json:"repo"`
	Project   string `json:"project,omitempty"`
	Author    string `json:"author,omitempty"`
	URL       string `json:"url,omitempty"`
	State     string `json:"state,omitempty"`
	HeadSHA   string `json:"head_sha,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Risk      string `json:"risk,omitempty"`
	// Rounds, Worked, the seconds its agents were at it, and Cost are those of its task.
	Rounds int      `json:"rounds,omitempty"`
	Worked int64    `json:"worked,omitempty"`
	Cost   *float64 `json:"cost_usd,omitempty"`
	// Summary is what it does, and Misses the first thing it lacks to be merged on its own, where its repository merges so.
	Summary string         `json:"summary,omitempty"`
	Misses  *watch.Missing `json:"misses,omitempty"`
	// Checks are kamar's own of the last round; Red says kamar knows that some of GitHub's fail, and Pending that some run.
	Checks  *prChecks `json:"checks,omitempty"`
	Red     bool      `json:"red,omitempty"`
	Pending bool      `json:"pending,omitempty"`
	// Auto says it is merged once its checks pass, asked by the user or by kamar, and Stayed why it did not go in then, by
	// its code in watch.
	Auto   string `json:"auto,omitempty"`
	Stayed string `json:"stayed,omitempty"`
	// Marked says that, for all that Stayed says, it is still merged on its own once GitHub lets it in.
	Marked bool `json:"marked,omitempty"`
	// WaitsTurn is how it waits for its turn to catch up with its base, with nothing for the user to do.
	WaitsTurn *watch.Waiting `json:"waits_turn,omitempty"`
	// Counts says it is one that waits for the user, unless it goes in on its own.
	Counts bool `json:"counts,omitempty"`
	// Draft says one that is closed was a draft, as it is again once it is reopened.
	Draft bool `json:"draft,omitempty"`
	// Mine says the user opened it, and Robot that a robot did.
	Mine  bool `json:"mine,omitempty"`
	Robot bool `json:"robot,omitempty"`
	// Stopped is failed or cancelled, for one whose task did not make it, with why.
	Stopped string      `json:"stopped,omitempty"`
	Why     string      `json:"why,omitempty"`
	WhyCode reason.Code `json:"why_code,omitempty"`
	// TaskState is that of a task that goes on, with its phase and its round while it runs.
	TaskState string `json:"task_state,omitempty"`
	Phase     string `json:"phase,omitempty"`
	Round     int    `json:"round,omitempty"`
	// Alone says kamar merged it with nobody asking; Ships is production for one that is out, and pending where its
	// repository publishes versions and none has it yet.
	Alone      bool   `json:"alone,omitempty"`
	Ships      string `json:"ships,omitempty"`
	Reverts    int    `json:"reverts,omitempty"`
	RevertedBy int    `json:"reverted_by,omitempty"`
	// At is when it was opened, merged or closed, or its task started.
	At *time.Time `json:"at,omitempty"`
}

type prChecks struct {
	Passed int `json:"passed"`
	Of     int `json:"of"`
}

const (
	autoUser  = "user"
	autoKamar = "kamar"

	shipsProduction = "production"
	shipsPending    = "pending"

	stoppedFailed    = "failed"
	stoppedCancelled = "cancelled"

	prOpen   = "open"
	prMerged = "merged"
	prClosed = "closed"
)

// prGroup is who an open pull request waits for.
type prGroup int

const (
	groupYours prGroup = iota
	groupOthers
	groupBots
	groupWorking
)

// prsRows is how many of the merged and closed ones come at least unless the request says, and prsMostRows the most it may.
const (
	prsRows     = 60
	prsMostRows = 100_000
)

// groupOf is the group of an open pull request: r is what its line says already, and t its task when kamar has it.
func groupOf(r prRow, t *store.Task) prGroup {
	switch {
	case t != nil && goesOn(t.State):
		return groupWorking
	case r.Auto != "" || r.WaitsTurn != nil:
		return groupWorking
	case r.Task != "" || r.Reverts != 0 || r.Mine:
		return groupYours
	case r.Robot:
		return groupBots
	}
	return groupOthers
}

func goesOn(s store.State) bool {
	return s == store.Running || s == store.Queued || s == store.Waiting
}

// robots are those GitHub does not mark as such in every pull request.
var robots = []string{"dependabot", "dependabot-preview", "renovate", "github-actions"}

func isRobot(author string) bool {
	return strings.HasSuffix(author, "[bot]") || slices.Contains(robots, strings.ToLower(author))
}

// prFilter is what the user looks for among all the pull requests kamar keeps.
type prFilter struct {
	words        []string
	repo, author string
	// state is open, merged or closed, and none for all.
	state string
	// rows is how many of the merged and closed ones are asked for.
	rows int
}

func filterOf(q url.Values) prFilter {
	f := prFilter{words: strings.Fields(strings.ToLower(q.Get("q"))), repo: q.Get("repo"), author: q.Get("author"), rows: prsRows}
	if state := q.Get("state"); state == prOpen || state == prMerged || state == prClosed {
		f.state = state
	}
	if n, err := strconv.Atoi(q.Get("rows")); err == nil && n > 0 {
		f.rows = min(n, prsMostRows)
	}
	return f
}

// wants says whether those of a state are asked for.
func (f prFilter) wants(state string) bool { return f.state == "" || f.state == state }

func (f prFilter) passes(title, repo, author string, more ...string) bool {
	if f.repo != "" && !strings.EqualFold(f.repo, repo) || f.author != "" && !strings.EqualFold(f.author, author) {
		return false
	}
	text := strings.ToLower(strings.Join(append(more, title, repo, author), " "))
	return !slices.ContainsFunc(f.words, func(w string) bool { return !strings.Contains(text, w) })
}

func (f prFilter) pull(p store.Pull) bool {
	return f.passes(p.Pull.Title, p.Repo, p.Pull.Author, pullKeyOf(p.Repo, p.Pull.Number), p.Pull.Head)
}

func (s *Server) getPrs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, err := s.prs(r.Context(), q.Get("project"), filterOf(q))
	replyPrs(w, v, err)
}

func replyPrs(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, errNoProject):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

// prReads is what the lines of the pull requests are made of.
type prReads struct {
	boardReads
	filter prFilter
	// me is the user on GitHub, empty when kamar does not know.
	me string
	// repos are kamar's, by their names in lower case.
	repos map[string]config.Repo
	// checked, auto, askedAt, inTurn, stayed and byKamar are flags of the pull requests, by pullKeyOf, and alone the ones
	// kamar merged by itself.
	checked, auto, askedAt, inTurn, stayed, byKamar map[string]string
	// behind are those that have to catch up with their base.
	behind       map[string]string
	stale, moved map[string]string
	alone        map[string]bool
	// justDone are the pull requests the user merged, closed or opened again and kamar still keeps as they were, as they
	// are now.
	justDone     []store.Pull
	undo, undone map[string]string
	// shipping says how far the merged ones got; nil where no line of theirs is drawn.
	shipping *mcp.Shipping
	// counting says only who each waits for is asked, so their lines say no more than that takes.
	counting bool
}

func (s *Server) prReads(ctx context.Context, project string, f prFilter) (*prReads, error) {
	b := &prReads{filter: f, repos: map[string]config.Repo{}, alone: map[string]bool{},
		boardReads: boardReads{Server: s, ctx: ctx, project: project, cfg: s.Config.Get(), now: s.now(), projects: map[string]string{}, byID: map[string]store.Task{}}}
	if project != "" && !slices.Contains(b.cfg.ProjectNames(), project) {
		return nil, fmt.Errorf("%w: %q", errNoProject, project)
	}
	for _, rp := range b.cfg.Repos {
		b.repos[strings.ToLower(s.Tools.RepoOf(ctx, rp.Source))] = rp
	}
	for _, rp := range b.cfg.ReposOf(project) {
		b.projects[strings.ToLower(s.Tools.RepoOf(ctx, rp.Source))] = rp.InProject()
	}
	var alone map[string]string
	for prefix, into := range map[string]*map[string]string{watch.ChecksRead("", 0): &b.checked, watch.AutoMerge("", 0): &b.auto, watch.AskedAt("", 0): &b.askedAt, watch.AskedInTurn("", 0): &b.inTurn, watch.ByKamar("", 0): &b.byKamar,
		watch.StaleChecks("", 0): &b.stale, watch.BasePending("", 0): &b.moved, watch.Stayed("", 0): &b.stayed, watch.BaseWait("", 0): &b.behind,
		watch.MergedAlone: &alone, watch.Undoing: &b.undo, watch.Undone: &b.undone} {
		flags, err := s.Store.FlagsWith(strings.TrimSuffix(prefix, "#0"))
		if err != nil {
			return nil, err
		}
		*into = flags
	}
	for _, pull := range alone {
		b.alone[pull] = true
	}
	var err error
	if b.me, err = s.userLogin(); err != nil {
		return nil, err
	}
	b.justDone, err = s.justDone()
	return b, err
}

func (s *Server) prs(ctx context.Context, project string, f prFilter) (prsView, error) {
	v := prsView{Open: []prRow{}, Days: []prDay{}}
	b, err := s.prReads(ctx, project, f)
	if err != nil {
		return v, err
	}
	if b.shipping, err = s.Tools.Shipping(ctx); err != nil {
		return v, err
	}
	if v.Repos, v.Authors, err = s.Store.PullNames(); err != nil {
		return v, err
	}
	if v.Repos == nil {
		v.Repos, v.Authors = []string{}, []string{}
	}
	v.Today = workdayOf(b.now, zoneOf(b.cfg)).Format(time.DateOnly)
	all, err := s.Store.EveryPull()
	if err != nil {
		return v, err
	}
	var ended []store.Pull
	for _, p := range append(b.left(all), b.justDone...) {
		if !b.lists(p) {
			continue
		}
		state, n := prClosed, &v.Counts.Closed
		if p.Pull.Open() {
			state, n = prOpen, &v.Counts.Open
		} else if p.Pull.Merged != nil {
			state, n = prMerged, &v.Counts.Merged
		}
		if *n++; state != prOpen && f.wants(state) {
			ended = append(ended, p)
		}
	}
	if f.wants(prOpen) {
		if v.Open, err = b.open(); err != nil {
			return v, err
		}
	}
	v.Days, v.More, err = b.ended(ended)
	return v, err
}

// lists says whether a pull request passes the filter. One still open in a repository taken out of the configuration waits
// for nobody, and is not in the list.
func (b *prReads) lists(p store.Pull) bool {
	if p.Pull.Open() && !b.has(p.Repo) {
		return false
	}
	return b.here(p.Repo) && b.filter.pull(p)
}

// open are the lines of the open pull requests.
func (b *prReads) open() ([]prRow, error) {
	pulls, err := b.Store.EveryOpenPull()
	if err != nil {
		return nil, err
	}
	pulls = append(b.left(pulls), slices.DeleteFunc(slices.Clone(b.justDone), func(p store.Pull) bool { return !p.Pull.Open() })...)
	pulls = slices.DeleteFunc(pulls, func(p store.Pull) bool { return !b.lists(p) })
	slices.SortStableFunc(pulls, func(x, y store.Pull) int { return y.Pull.Created.Compare(x.Pull.Created) })
	rows, err := b.rows(pulls)
	if err != nil {
		return nil, err
	}
	live, err := b.Store.LiveLines()
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if t, ok := b.byID[rows[i].Task]; ok && goesOn(t.State) {
			b.goingOn(&rows[i], t, live)
		}
	}
	slices.SortStableFunc(rows, func(x, y prRow) int { return ofRobot(x) - ofRobot(y) })
	return rows, nil
}

// ofRobot is 1 for a line that only a robot answers for, and 0 for any other.
func ofRobot(r prRow) int {
	if r.Robot && r.Task == "" && r.Reverts == 0 {
		return 1
	}
	return 0
}

// overAt is when one that is not open merged or, when it did not, closed.
func overAt(p store.Pull) time.Time {
	switch {
	case p.Pull.Merged != nil:
		return *p.Pull.Merged
	case p.Pull.Closed != nil:
		return *p.Pull.Closed
	}
	return p.Pull.Updated
}

// ended are the last days of those that merged or closed, whole, with as many of them as the filter asks for or some more,
// and whether there are others before.
func (b *prReads) ended(pulls []store.Pull) (days []prDay, more bool, err error) {
	loc := zoneOf(b.cfg)
	dayOf := func(p store.Pull) time.Time { return workdayOf(overAt(p), loc) }
	slices.SortFunc(pulls, func(x, y store.Pull) int {
		if n := overAt(y).Compare(overAt(x)); n != 0 {
			return n
		}
		if n := strings.Compare(x.Repo, y.Repo); n != 0 {
			return n
		}
		return y.Pull.Number - x.Pull.Number
	})
	n := min(len(pulls), b.filter.rows)
	for n > 0 && n < len(pulls) && dayOf(pulls[n]).Equal(dayOf(pulls[n-1])) {
		n++
	}
	days, more = []prDay{}, n < len(pulls)
	if n == 0 {
		return days, more, nil
	}
	var refs []store.PullRef
	for _, p := range pulls[:n] {
		refs = append(refs, store.PullRef{Repo: p.Repo, Number: p.Pull.Number})
	}
	whole, err := b.Store.PullsWhole(refs)
	if err != nil {
		return nil, false, err
	}
	byKey := map[string]store.Pull{}
	for _, p := range b.allSettled(whole) {
		byKey[pullKeyOf(p.Repo, p.Pull.Number)] = p
	}
	// One read from GitHub in between stays as it was found.
	shown := slices.Clone(pulls[:n])
	for i, p := range shown {
		if w, ok := byKey[pullKeyOf(p.Repo, p.Pull.Number)]; ok && !w.Pull.Open() {
			w.Pull.Merged, w.Pull.Closed, w.Pull.Updated = p.Pull.Merged, p.Pull.Closed, p.Pull.Updated
			shown[i] = w
		}
	}
	rows, err := b.rows(shown)
	if err != nil {
		return nil, false, err
	}
	texts, err := b.dayTexts(dayOf(shown[n-1]), dayOf(shown[0]).AddDate(0, 0, 1))
	if err != nil {
		return nil, false, err
	}
	for i, r := range rows {
		day := dayOf(shown[i]).Format(time.DateOnly)
		r.At = moment(overAt(shown[i]))
		keys := []string{"pull:" + r.Pull}
		if r.Task != "" {
			// The history has it by its task, when it is of one.
			keys = append(keys, "task:"+r.Task)
		}
		if w, of := texts.said(overAt(shown[i]), loc, keys...); of != "" {
			if r.Short = w.Title; w.Says != "" {
				r.Summary = w.Says
			}
		}
		if len(days) == 0 || days[len(days)-1].Day != day {
			days = append(days, prDay{Day: day})
		}
		d := &days[len(days)-1]
		d.Rows = append(d.Rows, r)
	}
	return days, more, nil
}

// rows are the lines of some pull requests whole: what each does, and what its task took.
func (b *prReads) rows(pulls []store.Pull) ([]prRow, error) {
	out := make([]prRow, len(pulls))
	if err := b.know(pulls); err != nil {
		return nil, err
	}
	var tasks []string
	for _, p := range pulls {
		if p.TaskID != "" {
			tasks = append(tasks, p.TaskID)
		}
	}
	costs, err := b.Store.Costs(tasks)
	if err != nil {
		return nil, err
	}
	says, all := map[int]*saying{}, map[*saying]bool{}
	for i, p := range pulls {
		row, counts := b.waits(p)
		row.Counts = counts
		if t, ok := b.byID[p.TaskID]; ok {
			row.Rounds, row.Worked = len(outlineOf(t).Rounds), int64(t.Worked/time.Second)
			if usd, ok := costs[t.ID]; ok {
				row.Cost = &usd
			}
			if row.Summary == "" && t.Text != "" {
				says[i] = b.texts.of(t.Text, true)
			}
		}
		if row.Summary == "" && says[i] == nil {
			says[i] = b.texts.of(openingOf(p.Pull.Body), false)
		}
		if s := says[i]; s != nil {
			all[s] = true
		}
		out[i] = row
	}
	but := shared(all)
	for i, s := range says {
		out[i].Summary = s.gist(!pulls[i].Pull.Open(), but)
	}
	return out, nil
}

// goingOn has a line say where its task is.
func (b *prReads) goingOn(row *prRow, t store.Task, live map[string]store.Lines) {
	r := outlineOf(t)
	row.TaskState, row.Round, row.At = string(t.State), len(r.Rounds), moment(t.Started)
	if t.State == store.Running {
		if !t.StopAsked.IsZero() {
			row.TaskState = "stopping"
		}
		if b.Data != "" {
			phase, round, _ := mcp.Phase(b.Data, t.ID)
			if row.Phase = phase; round > 0 {
				row.Round = round
			}
		}
	}
	if n := changedBy(live, t, r); n.Additions+n.Deletions > 0 {
		row.Additions, row.Deletions = n.Additions, n.Deletions
	}
}

// know reads at once the tasks of these pull requests, which their rows then have.
func (b *prReads) know(pulls []store.Pull) error {
	var ids []string
	for _, p := range pulls {
		if _, ok := b.byID[p.TaskID]; !ok && p.TaskID != "" {
			ids = append(ids, p.TaskID)
		}
	}
	tasks, err := b.Store.Glances(ids)
	for _, t := range tasks {
		b.byID[t.ID] = t
	}
	return err
}

// row is what a pull request says in its line, with its task when kamar has it.
func (b *prReads) row(p store.Pull) (prRow, *store.Task) {
	key := pullKeyOf(p.Repo, p.Pull.Number)
	r := prRow{Pull: key, Number: p.Pull.Number, Task: p.TaskID, Title: p.Pull.Title, Repo: p.Repo, Project: b.projects[strings.ToLower(p.Repo)],
		Author: p.Pull.Author, URL: p.Pull.URL, State: p.Pull.State, HeadSHA: p.Pull.HeadSHA,
		Mine: b.me != "" && strings.EqualFold(p.Pull.Author, b.me), Robot: isRobot(p.Pull.Author), At: moment(p.Pull.Created)}
	if !b.counting {
		r.Risk, r.Summary = b.briefed(p)
	}
	for _, f := range p.Files {
		r.Additions += f.Additions
		r.Deletions += f.Deletions
	}
	_, _ = fmt.Sscan(b.undo[key], &r.Reverts)
	var task *store.Task
	if p.TaskID != "" {
		t, ok := b.byID[p.TaskID]
		if !ok {
			found, err := b.Store.Glance(p.TaskID)
			if t, ok = found, err == nil; ok {
				b.byID[t.ID] = t
			}
		}
		if ok {
			task = &t
			if !b.counting {
				r.Checks = checksOf(t)
			}
		}
	}
	switch {
	case p.Pull.Merged != nil:
		r.State, r.At, r.Alone = "merged", moment(*p.Pull.Merged), b.alone[key]
		if n, err := strconv.Atoi(b.undone[key]); err == nil && !b.counting {
			// One closed without merging no longer undoes it, as in watch.UndoneBy, also before GitHub is read again.
			if by, err := b.Store.GetPull(p.Repo, n); err == nil {
				if by = b.settled(by); by.Pull.Open() || by.Pull.Merged != nil {
					r.RevertedBy = n
				}
			}
		}
		if b.shipping != nil {
			r.Ships = map[string]string{mcp.ShippedProduction: shipsProduction, mcp.ShippedToRelease: shipsPending}[b.shipping.Of(p)]
		}
		return r, task
	case !p.Pull.Open():
		r.Draft = p.Pull.Draft
		return r, task
	case p.Pull.Draft:
		r.State = "draft"
	}
	var read *watch.Checked
	if raw := b.checked[key]; raw != "" && json.Unmarshal([]byte(raw), &read) == nil && read.SHA == p.Pull.HeadSHA {
		r.Red, r.Pending = read.Failed > 0, read.Pending > 0
	}
	if b.behind[key] != "" {
		r.WaitsTurn = watch.WaitsTurn(b.Store, p)
	}
	// With a check in red it is not merged on its own, whoever asked, nor at a commit the user did not see.
	at := b.askedAt[key]
	// The round that brings one up to date pushes another, which kamar takes for the one they saw as it follows it next.
	moved := at != "" && at != p.Pull.HeadSHA && !strings.HasPrefix(b.inTurn[key], at+" ")
	if sha, why, _ := strings.Cut(b.stayed[key], " "); moved {
		r.Stayed = watch.StayedMoved
	} else if sha == p.Pull.HeadSHA {
		r.Stayed = why
	}
	// Kamar's own mark stays on whatever GitHub says, and one a check left out goes in once that check passes. One that
	// waits for its turn says so instead.
	kept := !moved && r.Stayed != "" && r.Stayed != watch.StayedChecks && r.WaitsTurn == nil
	switch {
	case b.auto[key] == "" || moved:
	case kept:
		r.Marked = true
	case !r.Red:
		if r.Auto, r.Stayed = autoUser, ""; b.byKamar[key] != "" && b.byKamar[key] != watch.Declined {
			r.Auto = autoKamar
		}
	}
	if task == nil {
		return r, nil
	}
	switch task.State {
	case store.Cancelled:
		r.Stopped = stoppedCancelled
	case store.NeedsHuman, store.NotDone, store.Failed:
		r.Stopped, r.Why = stoppedFailed, task.Error
		if r.Why == "" {
			r.Why = outlineOf(*task).Why
		}
		r.WhyCode = reason.CodeOf(r.Why)
	case store.Done:
		rp, ok := b.repos[strings.ToLower(p.Repo)]
		if r.Auto != "" || r.Reverts != 0 || !ok || !rp.MergesSafe() {
			break
		}
		lacks := watch.Lacks(rp, p, *task, read, watch.BaseState(p, b.stale[key], b.moved[key]))
		if watch.OnlyWaits(lacks) {
			// The gates kamar has yet to run on its base hide what its checks on GitHub lack, which may never come.
			if without := watch.Lacks(rp, p, *task, read, ""); !watch.OnlyWaits(without) {
				lacks = without
			}
		}
		switch {
		case b.byKamar[key] != watch.Declined && watch.OnlyWaits(lacks) && kept:
			r.Marked = true
		case b.byKamar[key] != watch.Declined && watch.OnlyWaits(lacks):
			r.Auto, r.Stayed = autoKamar, ""
		case len(lacks) > 0:
			r.Misses = &lacks[0]
		}
	}
	return r, task
}

// checksOf are the checks of the last round of a task that has some, as its page has them.
func checksOf(t store.Task) *prChecks {
	rounds := outlineOf(t).Rounds
	for i := len(rounds) - 1; i >= 0; i-- {
		if gs := rounds[i].Gates; len(gs) > 0 {
			c := &prChecks{Of: len(gs)}
			for _, g := range gs {
				if g.OK || g.Skipped != "" {
					c.Passed++
				}
			}
			return c
		}
	}
	return nil
}

// briefed is what the brief of a pull request says in its line: the highest level of its risks and what it does.
func (b *prReads) briefed(p store.Pull) (risk, summary string) {
	var br struct {
		Summary, Error string
		Risks          []struct{ Level string }
	}
	if len(p.Brief) == 0 || json.Unmarshal(p.Brief, &br) != nil || br.Error != "" || br.Summary == "" {
		return "", ""
	}
	for _, level := range []string{"high", "medium", "low"} {
		if slices.ContainsFunc(br.Risks, func(r struct{ Level string }) bool { return r.Level == level }) {
			risk = level
			break
		}
	}
	return risk, b.texts.of(br.Summary, false).gist(true, nil)
}

// userLogin is the user on GitHub: the one they connected or, without it, who signs kamar's pull requests, unless that
// is an app.
func (s *Server) userLogin() (string, error) {
	if u, ok := github.ReadUser(); ok && u.Login != "" {
		return u.Login, nil
	}
	signs, err := s.Store.TaskPullAuthor()
	if err != nil || isRobot(signs) {
		return "", err
	}
	return signs, nil
}

// goInAlone are the open pull requests that go in on their own, by pullKeyOf.
func (s *Server) goInAlone(ctx context.Context) (map[string]bool, error) {
	if s.Config == nil || s.Tools == nil {
		return nil, nil
	}
	b, err := s.prReads(ctx, "", prFilter{})
	if err != nil {
		return nil, err
	}
	b.counting = true
	pulls, err := b.Store.EveryOpenPull()
	if err != nil {
		return nil, err
	}
	pulls = append(b.left(pulls), b.justDone...)
	if err := b.know(pulls); err != nil {
		return nil, err
	}
	alone := map[string]bool{}
	for _, p := range pulls {
		if row, _ := b.row(p); p.Pull.Open() && b.has(p.Repo) && row.Auto != "" {
			alone[row.Pull] = true
		}
	}
	return alone, nil
}

// waits is what the line of a pull request says, and whether it is one that waits for the user, but for going in on its own:
// one of theirs, or one of someone else that is ready.
func (b *prReads) waits(p store.Pull) (prRow, bool) {
	row, t := b.row(p)
	still := row
	still.Auto = ""
	g := groupOf(still, t)
	return row, p.Pull.Open() && (g == groupYours || g == groupOthers && row.State != "draft")
}

// settledFor is how long what the user, or kamar as they asked, did on a pull request stands before kamar reads it again from GitHub.
const settledFor = 10 * time.Minute

// settledPull is what kamar did on a pull request: merged, closed or open.
type settledPull struct {
	state string
	at    time.Time
}

// settle keeps what was done on a pull request until kamar reads it from GitHub, so that nothing goes back.
func (s *Server) settle(key, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settledPulls == nil {
		s.settledPulls = map[string]settledPull{}
	}
	now := s.now()
	for k, d := range s.settledPulls {
		if now.Sub(d.at) > settledFor {
			delete(s.settledPulls, k)
		}
	}
	s.settledPulls[key] = settledPull{state, now}
}

// PullMerged has a pull request kamar just merged on its own be seen so before it is read again from GitHub.
func (s *Server) PullMerged(repo string, number int) { s.settle(pullKeyOf(repo, number), "merged") }

// on is a pull request as the user left it. Once kamar keeps it with something that happened later, that stands.
func (d settledPull) on(p store.Pull) store.Pull {
	switch {
	case p.Pull.Updated.After(d.at) || p.Pull.Merged != nil || p.Pull.Open() == (d.state == "open"):
	case d.state == "open":
		p.Pull.State = "open"
	default:
		at := d.at
		p.Pull.State, p.Pull.Updated = "closed", at
		if d.state == "merged" {
			p.Pull.Merged = &at
		}
	}
	return p
}

// settled is a pull request kamar keeps, as the user left it.
func (s *Server) settled(p store.Pull) store.Pull { return s.allSettled([]store.Pull{p})[0] }

func (s *Server) allSettled(pulls []store.Pull) []store.Pull {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(pulls)
	for i, p := range out {
		if d, ok := s.settledPulls[pullKeyOf(p.Repo, p.Pull.Number)]; ok && s.now().Sub(d.at) <= settledFor {
			out[i] = d.on(p)
		}
	}
	return out
}

// justDone are the pull requests the user merged, closed or opened again and kamar has not read since from GitHub, as
// they are now.
func (s *Server) justDone() ([]store.Pull, error) {
	s.mu.Lock()
	keys := slices.Sorted(maps.Keys(s.settledPulls))
	s.mu.Unlock()
	var out []store.Pull
	for _, key := range keys {
		repo, number, _ := strings.Cut(key, "#")
		n, _ := strconv.Atoi(number)
		p, err := s.Store.GetPull(repo, n)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if now := s.settled(p); now.Pull.State != p.Pull.State {
			out = append(out, now)
		}
	}
	return out, nil
}

// left are the pull requests that are not in justDone.
func (b *prReads) left(pulls []store.Pull) []store.Pull {
	return slices.DeleteFunc(pulls, func(p store.Pull) bool {
		return slices.ContainsFunc(b.justDone, func(d store.Pull) bool { return d.Repo == p.Repo && d.Pull.Number == p.Pull.Number })
	})
}
