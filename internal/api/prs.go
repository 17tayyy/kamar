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

// prsView is the page of the pull requests of kamar's app whole, by its groups, for one request to paint it. Each pull
// request is in one group alone.
type prsView struct {
	// Yours wait for the user's OK, those whose task did not make it last; Others are of other people, the drafts last,
	// and Bots of robots.
	Yours  []prRow `json:"yours"`
	Others []prRow `json:"others"`
	Bots   []prRow `json:"bots"`
	// Working are the ones kamar goes on with, or merges on its own, and the tasks that changed code and have none yet.
	Working []prRow `json:"working"`
	// Merged are those of today and yesterday, or the last ones when there is none, and with a filter the last that pass
	// it; Recent counts those of today and yesterday, and More says there are others before them.
	Merged []prRow `json:"merged"`
	Recent int     `json:"recent"`
	More   bool    `json:"more,omitempty"`
	// Closed are the last ones closed without merging, only when asked for, and ClosedAll how many there are.
	Closed    []prRow `json:"closed,omitempty"`
	ClosedAll int     `json:"closed_all,omitempty"`
	// Repos and Authors are those of every pull request kamar keeps, to filter by.
	Repos   []string `json:"repos"`
	Authors []string `json:"authors"`
}

// prRow is what a pull request says in a line, or a task that has none yet.
type prRow struct {
	Pull      string `json:"pull,omitempty"`
	Number    int    `json:"number,omitempty"`
	Task      string `json:"task,omitempty"`
	Title     string `json:"title"`
	Repo      string `json:"repo"`
	Project   string `json:"project,omitempty"`
	Author    string `json:"author,omitempty"`
	URL       string `json:"url,omitempty"`
	State     string `json:"state,omitempty"`
	HeadSHA   string `json:"head_sha,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Risk      string `json:"risk,omitempty"`
	Overlaps  []int  `json:"overlaps,omitempty"`
	// Summary is the first sentence of its brief, and Misses the first thing it lacks to be merged on its own, where its
	// repository merges so.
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
)

// prGroup is a group of the page that has open pull requests.
type prGroup int

const (
	groupYours prGroup = iota
	groupOthers
	groupBots
	groupWorking
)

// mergedPage and closedPage are how many merged and closed pull requests come at a time.
const (
	mergedPage = 40
	closedPage = 200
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
	// closed is how many pages of the closed ones come, none when they are not asked for.
	closed int
}

func filterOf(q url.Values) prFilter {
	closed, _ := strconv.Atoi(q.Get("closed"))
	return prFilter{words: strings.Fields(strings.ToLower(q.Get("q"))), repo: q.Get("repo"), author: q.Get("author"), closed: min(max(0, closed), 1000)}
}

func (f prFilter) on() bool { return len(f.words) > 0 || f.repo != "" || f.author != "" }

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

// getMergedPrs answers the pull requests merged before one of them, a page at a time.
func (s *Server) getMergedPrs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	b, err := s.prReads(r.Context(), q.Get("project"), filterOf(q))
	if err == nil {
		b.shipping, err = s.Tools.Shipping(r.Context())
	}
	if err != nil {
		replyPrs(w, nil, err)
		return
	}
	repo, number, _ := strings.Cut(q.Get("before"), "#")
	var n int
	if _, err := fmt.Sscan(number, &n); err != nil {
		fail(w, http.StatusBadRequest, errors.New("before is a pull request, as owner/name#number"))
		return
	}
	last, err := s.Store.GetPull(repo, n)
	// It may be one just merged, which the page has before it is read again from GitHub.
	if last = s.settled(last); err == nil && last.Pull.Merged == nil {
		err = fmt.Errorf("%w: %s is not merged", store.ErrNotFound, q.Get("before"))
	}
	if err != nil {
		replyPrs(w, nil, err)
		return
	}
	var v struct {
		Merged []prRow `json:"merged"`
		More   bool    `json:"more,omitempty"`
	}
	v.Merged, v.More, err = b.merged(store.MergedAt{At: *last.Pull.Merged, Repo: repo, Number: n}, time.Time{})
	replyPrs(w, v, err)
}

func replyPrs(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, errNoProject):
		fail(w, http.StatusBadRequest, err)
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

// prReads is what the groups of the page are made of.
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
	overlaps     map[string][]int
	// shipping says how far the merged ones got; nil where no line of theirs is drawn.
	shipping *mcp.Shipping
	// counting says only how many go in each group is asked for, so their lines say no more than that takes.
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
	v := prsView{Merged: []prRow{}}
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
	done, err := b.open(&v)
	if err != nil {
		return v, err
	}
	_, yesterday := b.days()
	since := yesterday
	if f.on() {
		since = time.Time{}
	}
	rows, more, err := b.merged(store.MergedAt{}, since)
	if err != nil {
		return v, err
	}
	if len(rows)+len(done) == 0 && !f.on() {
		if rows, more, err = b.merged(store.MergedAt{}, time.Time{}); err != nil {
			return v, err
		}
	}
	v.Merged, v.More = append(append([]prRow{}, done...), rows...), more
	for _, r := range v.Merged {
		if !moments(r.At).Before(yesterday) {
			v.Recent++
		}
	}
	if f.closed > 0 {
		closed, err := s.Store.ClosedPulls()
		closed = append(b.did(func(p store.Pull) bool { return !p.Pull.Open() && p.Pull.Merged == nil }), b.left(closed)...)
		if err == nil {
			err = b.know(closed)
		}
		if err != nil {
			return v, err
		}
		v.Closed = []prRow{}
		for _, p := range closed {
			if !b.here(p.Repo) || !f.pull(p) {
				continue
			}
			if v.ClosedAll++; len(v.Closed) < f.closed*closedPage {
				row, _ := b.row(p)
				row.At = moment(p.Pull.Updated)
				v.Closed = append(v.Closed, row)
			}
		}
	}
	return v, nil
}

// open puts the open pull requests, and the tasks that changed code and have none yet, in their groups. It gives those
// that kamar just merged and has not read again from GitHub.
func (b *prReads) open(v *prsView) ([]prRow, error) {
	v.Yours, v.Others, v.Bots, v.Working = []prRow{}, []prRow{}, []prRow{}, []prRow{}
	pulls, err := b.Store.EveryOpenPull()
	if err != nil {
		return nil, err
	}
	pulls = append(b.left(pulls), b.did(func(p store.Pull) bool { return p.Pull.Open() })...)
	landed := b.did(func(p store.Pull) bool { return p.Pull.Merged != nil })
	if !b.counting {
		b.overlaps = watch.Overlaps(pulls)
	}
	tasks, err := b.Store.OnBoard(b.now.Add(time.Hour))
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		b.byID[t.ID] = t
	}
	if err := b.know(append(slices.Clone(pulls), landed...)); err != nil {
		return nil, err
	}
	live, err := b.Store.LiveLines()
	if err != nil {
		return nil, err
	}
	has := map[string]bool{}
	var stopped, drafts, waiting []prRow
	for _, p := range pulls {
		has[p.TaskID] = true
		// One still open in a repository taken out of the configuration waits for nobody.
		if !b.has(p.Repo) || !b.filter.pull(p) {
			continue
		}
		row, t := b.row(p)
		switch groupOf(row, t) {
		case groupWorking:
			if t != nil && goesOn(t.State) {
				b.goingOn(&row, *t, live)
				v.Working = append(v.Working, row)
			} else {
				waiting = append(waiting, row)
			}
		case groupBots:
			v.Bots = append(v.Bots, row)
		case groupYours:
			if row.Stopped != "" {
				stopped = append(stopped, row)
			} else {
				v.Yours = append(v.Yours, row)
			}
		case groupOthers:
			if row.State == "draft" {
				drafts = append(drafts, row)
			} else {
				v.Others = append(v.Others, row)
			}
		}
	}
	for _, t := range tasks {
		name := b.Tools.RepoOf(b.ctx, t.Source)
		if t.State != store.Running || has[t.ID] || !b.has(name) || !b.filter.passes(firstLine(t.Text, 120), name, "") {
			continue
		}
		row := prRow{Task: t.ID, Title: firstLine(t.Text, 120), Repo: name, Project: b.projects[strings.ToLower(name)]}
		if b.goingOn(&row, t, live); row.Additions+row.Deletions > 0 {
			v.Working = append(v.Working, row)
		}
	}
	for _, rows := range [][]prRow{v.Yours, stopped, v.Others, drafts, v.Bots, waiting} {
		newestFirst(rows)
	}
	newestFirst(v.Working)
	v.Yours, v.Others, v.Working = append(v.Yours, stopped...), append(v.Others, drafts...), append(v.Working, waiting...)
	var done []prRow
	for _, p := range landed {
		if b.has(p.Repo) && b.filter.pull(p) {
			row, _ := b.row(p)
			done = append(done, row)
		}
	}
	newestFirst(done)
	return done, nil
}

func newestFirst(rows []prRow) {
	slices.SortStableFunc(rows, func(x, y prRow) int { return moments(y.At).Compare(moments(x.At)) })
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
		Author: p.Pull.Author, URL: p.Pull.URL, State: p.Pull.State, HeadSHA: p.Pull.HeadSHA, Overlaps: b.overlaps[key],
		Mine: b.me != "" && strings.EqualFold(p.Pull.Author, b.me), Robot: isRobot(p.Pull.Author), At: moment(p.Pull.Created)}
	if !b.counting {
		r.Risk, r.Summary = briefed(p)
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

// briefed is what the brief of a pull request says in its line: the highest level of its risks and its first sentence.
func briefed(p store.Pull) (risk, summary string) {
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
	line := firstLine(br.Summary, 400)
	for i := range line {
		if i > 0 && strings.ContainsRune(".!?", rune(line[i-1])) && line[i] == ' ' {
			return risk, line[:i]
		}
	}
	return risk, line
}

// merged are the pull requests merged before one, the last first: all of them from since on, or a page of them without
// it. It says whether there are others before those.
func (b *prReads) merged(before store.MergedAt, since time.Time) ([]prRow, bool, error) {
	out := []prRow{}
	const batch = 200
	for {
		pulls, err := b.Store.MergedPulls(before, batch)
		if err == nil {
			err = b.know(pulls)
		}
		if err != nil {
			return nil, false, err
		}
		for _, p := range pulls {
			if !b.here(p.Repo) || !b.filter.pull(p) {
				continue
			}
			if since.IsZero() && len(out) == mergedPage || p.Pull.Merged.Before(since) {
				return out, true, nil
			}
			row, _ := b.row(p)
			out = append(out, row)
		}
		if len(pulls) < batch {
			return out, false, nil
		}
		last := pulls[len(pulls)-1]
		before = store.MergedAt{At: *last.Pull.Merged, Repo: last.Repo, Number: last.Pull.Number}
	}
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

// pullsWaiting counts the pull requests that wait for the user, as the page has them: theirs, and those of other people
// that are ready. goIn are those that go in on their own, by pullKeyOf.
func (s *Server) pullsWaiting(ctx context.Context) (n int, goIn map[string]bool, err error) {
	if s.Config == nil || s.Tools == nil {
		return 0, nil, nil
	}
	b, err := s.prReads(ctx, "", prFilter{})
	if err != nil {
		return 0, nil, err
	}
	b.counting = true
	var v prsView
	if _, err := b.open(&v); err != nil {
		return 0, nil, err
	}
	goIn = map[string]bool{}
	for _, r := range v.Working {
		goIn[r.Pull] = r.Auto != ""
	}
	n = len(v.Yours)
	for _, r := range v.Others {
		if r.State != "draft" {
			n++
		}
	}
	return n, goIn, nil
}

// waits is what the line of an open pull request says, and whether it is one of those pullsWaiting has, but for going in
// on its own.
func (b *prReads) waits(p store.Pull) (prRow, bool) {
	row, t := b.row(p)
	still := row
	still.Auto = ""
	g := groupOf(still, t)
	return row, g == groupYours || g == groupOthers && row.State != "draft"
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

// did are those of justDone that are so, and left the pull requests that are not in it.
func (b *prReads) did(so func(store.Pull) bool) []store.Pull {
	return slices.DeleteFunc(slices.Clone(b.justDone), func(p store.Pull) bool { return !so(p) })
}

func (b *prReads) left(pulls []store.Pull) []store.Pull {
	return slices.DeleteFunc(pulls, func(p store.Pull) bool {
		return slices.ContainsFunc(b.justDone, func(d store.Pull) bool { return d.Repo == p.Repo && d.Pull.Number == p.Pull.Number })
	})
}
