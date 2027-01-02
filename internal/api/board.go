package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// boardView is the board of kamar's app whole, by its columns, for one request to paint it. Each thing is in one column
// alone, but for a task that did not make it with its pull request open, or one that goes on with decisions of its pull
// request to settle, which wait apart.
type boardView struct {
	// Ideas are the ones that wait to be made an issue or dropped, in their order.
	Ideas []boardIdea `json:"ideas"`
	// Issues are the tasks of the backlog and the open issues of kamar's own, in the order they start in, and then the open
	// ones of GitHub and Linear with no task.
	Issues  []boardIssue `json:"issues"`
	Working []boardWork  `json:"working"`
	Waiting []boardWait  `json:"waiting"`
	Ended   []boardEnded `json:"ended"`
	// Resolved is what the user settled today of what waited for them.
	Resolved []boardResolved `json:"resolved"`
	// EndedYesterday are the works of the day before, as the history counts them.
	EndedYesterday int `json:"ended_yesterday"`
	// YesterdayBy is EndedYesterday by project, for an app that filters the board itself.
	YesterdayBy map[string]int `json:"yesterday_by,omitempty"`
	// GitHub and Linear say how the last reading of their issues went: ok, error, reading while kamar reads them for the
	// first time, or none.
	GitHub sourceState `json:"github"`
	Linear sourceState `json:"linear"`
}

// boardCard is what a card of any column says. Machine is "server" for kamar's server and "any" for the first that can.
type boardCard struct {
	Task    string `json:"task,omitempty"`
	Title   string `json:"title"`
	Repo    string `json:"repo,omitempty"`
	Project string `json:"project,omitempty"`
	Issue   string `json:"issue,omitempty"`
	// IssueKind is the source of its issue: kamar, github or linear.
	IssueKind string `json:"issue_kind,omitempty"`
	Machine   string `json:"machine,omitempty"`
	// Gist is what it is about, in as many words as a card has room for: why it is asked or, of one that ended, what it did.
	Gist string `json:"gist,omitempty"`
	// says is what its text says, which its Gist comes from.
	says *saying
}

// How an issue of the board starts.
const (
	startsAlone  = "alone"
	startsPerson = "person"
	startsAfter  = "after"
)

// boardIdea is an open idea.
type boardIdea struct {
	ID string `json:"id"`
	// Title is the first line of its text.
	Title   string    `json:"title"`
	Text    string    `json:"text"`
	Project string    `json:"project,omitempty"`
	Files   int       `json:"files,omitempty"`
	From    string    `json:"from"`
	Session string    `json:"session,omitempty"`
	At      time.Time `json:"at"`
	// Gist is what it says after its title, in as many words as a card has room for.
	Gist string `json:"gist,omitempty"`
}

// boardIssue is a task of the backlog, or an open issue with no task yet.
type boardIssue struct {
	boardCard
	// Kind is the source its issue is in: kamar, github or linear, or none for a task of no issue.
	Kind string `json:"kind,omitempty"`
	// Defined says one of kamar's own has a definition, and Files how many captures it has.
	Defined       bool     `json:"defined,omitempty"`
	Files         int      `json:"files,omitempty"`
	URL           string   `json:"url,omitempty"`
	Labels        []string `json:"labels,omitempty"`
	Priority      int      `json:"priority,omitempty"`
	PriorityLabel string   `json:"priority_label,omitempty"`
	// Points is how many things its text says have to be so for it to be done.
	Points int `json:"points,omitempty"`
	// Parts is how many open issues are a part of it, PartOf the one it is a part of, and Behind how many of the board go
	// after it.
	Parts  int       `json:"parts,omitempty"`
	PartOf *boardRef `json:"part_of,omitempty"`
	Behind int       `json:"behind,omitempty"`
	// By is who opened one of GitHub or Linear, unless it was the user, and Opened when.
	By     string     `json:"by,omitempty"`
	Opened *time.Time `json:"opened,omitempty"`
	// Starts is alone, person, when only a person starts it, or after, when it starts once those of After are in.
	Starts string     `json:"starts"`
	After  []boardRef `json:"after,omitempty"`
	// Waits is why a task does not start now, one of queue's Waits, and Until when the plan lets it.
	Waits string     `json:"waits,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	// At is when it was made, or when it last changed for one of GitHub or Linear, whose lists say that.
	At *time.Time `json:"at,omitempty"`
}

// boardRef is a task, or an issue of kamar's own by its reference.
type boardRef struct {
	Task  string `json:"task,omitempty"`
	Issue string `json:"issue,omitempty"`
	Title string `json:"title,omitempty"`
}

// boardWork is a task that runs, or waits in the queue.
type boardWork struct {
	boardCard
	// State is running, stopping or queued.
	State string `json:"state"`
	Phase string `json:"phase,omitempty"`
	Round int    `json:"round,omitempty"`
	// Since is when it started to run, or was made for one in the queue.
	Since     *time.Time `json:"since,omitempty"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	// Doing is the last tool its agent used, as the agent events of the stream say those that come after; none while no
	// agent works, as when its worktree is made ready or its gates run.
	Doing *part `json:"doing,omitempty"`
	// Waits is what one in the queue waits for, one of queue's Waits, or nothing when it is about to start; Until is when
	// the plan lets it go on, for one that runs too.
	Waits string     `json:"waits,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

// The kinds of what waits on the board that the inbox does not tell apart: a task's question and the secret it lacks.
const (
	boardQuestion = "question"
	boardSecret   = "secret"
)

// boardWait is a work that waits for the user, once however many things it waits for: with a question it is that, and
// Pull its pull request; a pull request with decisions to settle has them in Decisions. Key is that of the first
// of them.
type boardWait struct {
	boardCard
	Key  string `json:"key"`
	Kind string `json:"kind"`
	// Since is when it started to wait.
	Since       *time.Time    `json:"since,omitempty"`
	Question    string        `json:"question,omitempty"`
	Context     string        `json:"context,omitempty"`
	Options     []boardOption `json:"options,omitempty"`
	Recommended int           `json:"recommended,omitempty"`
	// Round, Additions and Deletions are how far a task that asks got: its last round, and the lines its rounds changed.
	Round     int `json:"round,omitempty"`
	Additions int `json:"additions,omitempty"`
	Deletions int `json:"deletions,omitempty"`
	// NoAgent says the agent of a question's task cannot go on, so only the options that do not reach it can be picked.
	NoAgent   bool           `json:"no_agent,omitempty"`
	Secret    string         `json:"secret,omitempty"`
	Pull      *boardPull     `json:"pull,omitempty"`
	Decisions *pullQuestions `json:"decisions,omitempty"`
	Proposal  string         `json:"proposal,omitempty"`
	// More is how many things a proposal has beside the one its title says.
	More int `json:"more,omitempty"`
	// Missing says the user approved the proposal and some of its issues were not created: its title is that of the first,
	// and Since when the last failed.
	Missing *boardMissing `json:"missing,omitempty"`
	Setup   string        `json:"setup,omitempty"`
}

// boardMissing is how many issues of a proposal were not created, and of how many kamar does not know.
type boardMissing struct {
	Failed int `json:"failed,omitempty"`
	Unsure int `json:"unsure,omitempty"`
	title  string
}

func missingOf(p store.Proposal) *boardMissing {
	m := &boardMissing{}
	for _, it := range p.Items {
		if !it.Missing() {
			continue
		}
		if m.Failed+m.Unsure == 0 {
			m.title = it.Title
		}
		if it.Made.State == store.IssueFailed {
			m.Failed++
		} else {
			m.Unsure++
		}
	}
	return m
}

// boardOption is an option of a question, by the number answer_task takes.
type boardOption struct {
	Option int    `json:"option"`
	Label  string `json:"label"`
	Effect string `json:"effect,omitempty"`
	Does   string `json:"does,omitempty"`
}

type boardPull struct {
	Pull      string `json:"pull"`
	Number    int    `json:"number"`
	URL       string `json:"url"`
	Author    string `json:"author"`
	State     string `json:"state"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	HeadSHA   string `json:"head_sha,omitempty"`
	Rounds    int    `json:"rounds,omitempty"`
	// Risk is the highest level of the risks its brief found: high, medium or low; none without a brief or risks.
	Risk string `json:"risk,omitempty"`
	// Counts says it is one that waits for the user, unless it goes in on its own. Auto, Pending and Red are those of its
	// line in the history.
	Counts  bool   `json:"counts,omitempty"`
	Auto    string `json:"auto,omitempty"`
	Pending bool   `json:"pending,omitempty"`
	Red     bool   `json:"red,omitempty"`
	// WaitsTurn is how it waits for its turn to catch up with its base, which is not for the user to do.
	WaitsTurn *watch.Waiting `json:"waits_turn,omitempty"`
	Image     *boardImage    `json:"image,omitempty"`
}

type boardImage struct {
	Round int    `json:"round"`
	Name  string `json:"name"`
	URL   string `json:"url"`
}

// How what ended did.
const (
	endedFailed     = "failed"
	endedReport     = "report"
	endedProduction = "production"
	endedMerged     = "merged"
	endedClosed     = "closed"
	endedDone       = "done"
)

// boardEnded is a task that ended today, or one that did not make it, whenever that was, until the user has it go on,
// drops it or leaves it so; or someone else's pull request merged today.
type boardEnded struct {
	boardCard
	// Kind is failed for a task that did not make it, report, production or merged for one whose pull request went in,
	// closed for one whose pull request did not, or done.
	Kind    string      `json:"kind"`
	State   store.State `json:"state,omitempty"`
	Ended   *time.Time  `json:"ended"`
	Why     string      `json:"why,omitempty"`
	WhyCode reason.Code `json:"why_code,omitempty"`
	// AfterMerge says that its pull request went in, and what did not make it came after.
	AfterMerge bool `json:"after_merge,omitempty"`
	// CanGoOn says whether one that did not make it can go on with what the user says.
	CanGoOn bool `json:"can_go_on,omitempty"`
	// Lacks is what kamar could not publish of one: pull, its pull request, or branch, its branch. Publishing says it is
	// left to its computer to publish, once that is on.
	Lacks      string `json:"lacks,omitempty"`
	Publishing bool   `json:"publishing,omitempty"`
	Rounds     int    `json:"rounds,omitempty"`
	// Worked is how many seconds it worked.
	Worked int64 `json:"worked,omitempty"`
	// Additions, Deletions and Files are what it changed: its lines, and how many files they are in.
	Additions int    `json:"additions,omitempty"`
	Deletions int    `json:"deletions,omitempty"`
	Files     int    `json:"files,omitempty"`
	Pull      string `json:"pull,omitempty"`
	URL       string `json:"url,omitempty"`
}

func (s *Server) getBoard(w http.ResponseWriter, r *http.Request) {
	v, err := s.board(r.Context(), r.URL.Query().Get("project"))
	switch {
	case errors.Is(err, errNoProject):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

var errNoProject = errors.New("no such project")

// boardReads is what the columns of the board are made of.
type boardReads struct {
	*Server
	ctx     context.Context
	project string
	cfg     config.Config
	now     time.Time
	// projects are the projects of kamar's repositories, by their names in lower case.
	projects map[string]string
	tasks    []store.Task
	byID     map[string]store.Task
	// pulls are the pull requests that are open or moved since yesterday, by pullKeyOf in byKey.
	pulls []store.Pull
	byKey map[string]store.Pull
	// waits are the tasks and pull requests in the column of what waits.
	waits map[string]bool
	// prs says of a pull request what the list of them does.
	prs *prReads
}

func (s *Server) board(ctx context.Context, project string) (boardView, error) {
	b := boardReads{Server: s, ctx: ctx, project: project, cfg: s.Config.Get(), now: s.now(), projects: map[string]string{},
		byID: map[string]store.Task{}, byKey: map[string]store.Pull{}, waits: map[string]bool{}}
	if project != "" && !slices.Contains(b.cfg.ProjectNames(), project) {
		return boardView{}, fmt.Errorf("%w: %q", errNoProject, project)
	}
	s.FollowProjects()
	for _, rp := range b.cfg.ReposOf(project) {
		b.projects[strings.ToLower(s.Tools.RepoOf(ctx, rp.Source))] = rp.InProject()
	}
	today, yesterday := b.days()
	all, err := s.Store.OnBoard(yesterday)
	if err != nil {
		return boardView{}, err
	}
	for _, t := range all {
		b.byID[t.ID] = t
		if b.here(s.Tools.RepoOf(ctx, t.Source)) {
			b.tasks = append(b.tasks, t)
		}
	}
	if b.pulls, err = s.Store.PullsSince(yesterday, 5000); err != nil {
		return boardView{}, err
	}
	b.pulls = s.allSettled(b.pulls)
	for _, p := range b.pulls {
		b.byKey[pullKeyOf(p.Repo, p.Pull.Number)] = p
	}
	if b.prs, err = s.prReads(ctx, "", prFilter{}); err != nil {
		return boardView{}, err
	}
	b.prs.counting, b.prs.byID = true, maps.Clone(b.byID)
	look, err := s.autostart().Look(b.now)
	if err != nil {
		return boardView{}, err
	}
	var v boardView
	// What waits goes first: the other columns leave it out.
	var issues openList
	var noIdeas error
	var reads sync.WaitGroup
	reads.Go(func() { issues = s.openIssues(ctx, project, onTheBoard, s.last) })
	reads.Go(func() { v.Ideas, noIdeas = b.ideas() })
	waiting, err := b.waiting(all)
	reads.Wait()
	if err != nil {
		return v, err
	}
	if noIdeas != nil {
		return v, noIdeas
	}
	v.Waiting = waiting
	v.GitHub, v.Linear = issues.github, issues.linear
	if v.Issues, err = b.issues(look, issues); err != nil {
		return v, err
	}
	if v.Working, err = b.working(look, all); err != nil {
		return v, err
	}
	shipping, err := s.Tools.Shipping(ctx)
	if err != nil {
		return v, err
	}
	h, err := s.historyReads(ctx, project, shipping)
	if err != nil {
		return v, err
	}
	if v.Ended, err = b.ended(today, h); err != nil {
		return v, err
	}
	if v.Resolved, err = b.resolved(today); err != nil {
		return v, err
	}
	b.gists(&v)
	v.YesterdayBy, err = h.worksBy(yesterday, today)
	for _, n := range v.YesterdayBy {
		v.EndedYesterday += n
	}
	return v, err
}

// worksBy are how many works of the history are of the days from from until to, by project.
func (h *historyReads) worksBy(from, to time.Time) (map[string]int, error) {
	rows, err := h.ended(from, to)
	if err != nil {
		return nil, err
	}
	by := map[string]int{}
	for _, r := range rows {
		if r.isWork() {
			by[r.Project]++
		}
	}
	return by, nil
}

// days are when today and yesterday start where the user is.
func (b boardReads) days() (today, yesterday time.Time) {
	loc := zoneOf(b.cfg)
	day := workdayOf(b.now, loc)
	return workdayStart(day, loc), workdayStart(day.AddDate(0, 0, -1), loc)
}

// here says whether what is of the repository called name is on the board: all of it without a project.
func (b boardReads) here(name string) bool { return b.project == "" || b.has(name) }

// has says whether the repository called name is still one of kamar's, and of the board's project.
func (b boardReads) has(name string) bool {
	_, ok := b.projects[strings.ToLower(name)]
	return ok
}

func (b boardReads) card(t store.Task) boardCard {
	name := b.Tools.RepoOf(b.ctx, t.Source)
	return boardCard{Task: t.ID, Title: headline(t.Text), Repo: name, Project: b.projects[strings.ToLower(name)], Issue: t.IssueRef(), IssueKind: t.IssueKind(),
		Machine: store.MachineKey(t.Machine), says: b.texts.of(t.Text, true)}
}

// gists have each card say what it is about, once all are there: what several say alike tells none of them apart.
func (b boardReads) gists(v *boardView) {
	all := map[*saying]bool{}
	each := func(to func(c *boardCard, done bool)) {
		for i := range v.Issues {
			to(&v.Issues[i].boardCard, false)
		}
		for i := range v.Working {
			to(&v.Working[i].boardCard, false)
		}
		for i := range v.Waiting {
			to(&v.Waiting[i].boardCard, false)
		}
		for i := range v.Ended {
			// Of one that did not make it, why is what matters.
			if e := &v.Ended[i]; e.Kind != endedFailed || e.Why == "" {
				to(&e.boardCard, true)
			}
		}
	}
	each(func(c *boardCard, _ bool) {
		if c.says != nil {
			all[c.says] = true
		}
	})
	but := shared(all)
	each(func(c *boardCard, done bool) {
		if c.says != nil && c.Gist == "" {
			c.Gist = c.says.gist(done, but)
		}
	})
}

// ideas are the open ideas of the board's project.
func (b boardReads) ideas() ([]boardIdea, error) {
	all, err := b.Store.OpenIdeas()
	if err != nil {
		return nil, err
	}
	out := []boardIdea{}
	for _, i := range all {
		if b.project == "" || i.Project == b.project {
			out = append(out, boardIdea{ID: i.ID, Title: headline(i.Text), Text: clip(i.Text, ideaTextMost), Project: i.Project, Files: len(i.Files), From: i.Origin, Session: i.Session, At: i.Created,
				Gist: b.texts.of(i.Text, true).gist(false, nil)})
		}
	}
	return out, nil
}

// ideaTextMost is how much of an idea's text the board gives.
const ideaTextMost = 400

// refs name what a card goes after.
func (b boardReads) refs(after []string, own map[string]store.OwnIssue) []boardRef {
	var out []boardRef
	for _, id := range after {
		if ref, ok := store.OwnRef(id); ok {
			out = append(out, boardRef{Issue: ref, Title: own[ref].Title})
		} else {
			out = append(out, boardRef{Task: id, Title: b.titleOf(id)})
		}
	}
	return out
}

func (b boardReads) issues(look queue.Look, list openList) ([]boardIssue, error) {
	open := list.issues
	out := []boardIssue{}
	outlooks := map[string]queue.Outlook{}
	place := map[string]int{}
	for i, o := range look.Tasks {
		outlooks[o.Task], place[o.Task] = o, look.Tasks[i].Position
	}
	refs := map[string]issueView{}
	for _, i := range open {
		refs[strings.ToLower(i.Ref)] = i
	}
	// me is the user where each is kept. Linear gives those of the user and those of nobody, so whoever one is assigned to is
	// the user.
	parts, me := map[string]int{}, map[string]string{kindGitHub: b.prs.me}
	for _, i := range open {
		if i.Parent != nil {
			parts[i.Parent.Issue]++
		}
		if i.Kind == kindLinear && i.Assignee != "" {
			me[kindLinear] = i.Assignee
		}
	}
	inProjects(b.cfg, look.Own)
	own := make(map[string]store.OwnIssue, len(look.Own))
	for _, i := range look.Own {
		own[i.Ref] = i
	}
	for _, t := range b.tasks {
		o, ok := outlooks[t.ID]
		if t.State != store.Backlog || !ok || b.waits[t.ID] {
			continue
		}
		c := boardIssue{boardCard: b.card(t), Kind: t.IssueKind(), Starts: startsPerson, Waits: o.Waits, Until: moment(o.Until), After: b.refs(o.After, own), At: moment(t.Created)}
		c.Machine = store.MachineKey(o.Machine)
		if o.Waits == queue.WaitsAfter {
			c.Starts = startsAfter
		} else if b.autostart().StartsAlone(t) {
			c.Starts = startsAlone
		}
		if i, ok := refs[strings.ToLower(t.Issue)]; ok && t.Issue != "" {
			c.of(i, parts[i.Ref], me[i.Kind])
		}
		out = append(out, c)
	}
	for _, o := range look.Issues {
		i, ok := own[o.Issue]
		if !ok || b.project != "" && i.Project != b.project {
			continue
		}
		c := boardIssue{boardCard: boardCard{Title: i.Title, Repo: b.repoOf(b.ctx, i.Source), Project: i.Project, Issue: i.Ref, IssueKind: kindOwn, Machine: store.MachineKey(o.Machine),
			says: b.texts.of(factory.IssueText(i, b.cfg.Strange.Language), false)}, Kind: kindOwn,
			Defined: !i.Definition.Empty(), Files: len(i.Files), Labels: i.Labels, Priority: i.Priority, PriorityLabel: priorityLabel(i.Priority), Starts: startsPerson,
			Waits: o.Waits, Until: moment(o.Until), After: b.refs(o.After, own), At: moment(i.Created)}
		if o.Waits == queue.WaitsAfter {
			c.Starts = startsAfter
		} else if b.autostart().IssueStartsAlone(i) {
			c.Starts = startsAlone
		}
		place[i.Ref] = o.Position
		out = append(out, c)
	}
	at := func(c boardIssue) int {
		if c.Task != "" {
			return place[c.Task]
		}
		return place[c.Issue]
	}
	slices.SortStableFunc(out, func(x, y boardIssue) int { return at(x) - at(y) })
	taken, err := b.Store.IssuesWithTask()
	if err != nil {
		return nil, err
	}
	for _, i := range open {
		if taken[strings.ToLower(i.Ref)] {
			continue
		}
		c := boardIssue{boardCard: boardCard{Title: i.Title, Repo: i.Repo, Project: b.projects[strings.ToLower(i.Repo)], Issue: i.Ref, IssueKind: i.Kind, says: b.texts.of(i.Body, false)}, Kind: i.Kind, Starts: startsPerson, At: moment(i.Updated)}
		c.of(i, parts[i.Ref], me[i.Kind])
		out = append(out, c)
	}
	behind := map[boardRef]int{}
	for _, c := range out {
		for _, a := range c.After {
			behind[boardRef{Task: a.Task, Issue: a.Issue}]++
		}
	}
	for i := range out {
		c := &out[i]
		if c.says != nil {
			c.Points = c.says.points
		}
		if c.Task != "" {
			c.Behind = behind[boardRef{Task: c.Task}]
		}
		if c.Kind == kindOwn {
			c.Behind += behind[boardRef{Issue: c.Issue}]
		}
	}
	return out, nil
}

// of has a card say what only its issue does.
func (c *boardIssue) of(i issueView, parts int, me string) {
	c.URL, c.Labels, c.Priority, c.PriorityLabel = i.URL, i.Labels, i.Priority, i.PriorityLabel
	c.Parts, c.PartOf, c.Opened = parts, i.Parent, i.Created
	if !strings.EqualFold(i.Creator, me) {
		c.By = i.Creator
	}
}

func (b boardReads) titleOf(id string) string {
	t, ok := b.byID[id]
	if !ok {
		var err error
		if t, err = b.Store.Glance(id); err != nil {
			return ""
		}
	}
	return headline(t.Text)
}

func (b boardReads) working(look queue.Look, all []store.Task) ([]boardWork, error) {
	live, err := b.Store.LiveLines()
	if err != nil {
		return nil, err
	}
	waits, err := b.queueWaits(look, all)
	if err != nil {
		return nil, err
	}
	running, queued := []boardWork{}, []boardWork{}
	for _, t := range inQueueOrder(b.tasks) {
		if t.State != store.Running && t.State != store.Queued {
			continue
		}
		r := outlineOf(t)
		c := boardWork{boardCard: b.card(t), State: string(t.State), Round: len(r.Rounds), Since: moment(t.Created)}
		n := changedBy(live, t, r)
		c.Additions, c.Deletions = n.Additions, n.Deletions
		if t.State == store.Queued {
			c.Waits = waits[t.ID]
			if c.Waits == queue.WaitsPlan {
				c.Until = moment(look.Held)
			}
			queued = append(queued, c)
			continue
		}
		if !t.StopAsked.IsZero() {
			c.State = "stopping"
		}
		c.Since, c.Until = moment(t.Started), moment(r.PlanWait)
		if b.Data != "" {
			phase, round, log := mcp.Phase(b.Data, t.ID)
			c.Phase, c.Doing = phase, doingNow(log)
			if round > 0 {
				c.Round = round
			}
		}
		running = append(running, c)
	}
	return append(running, queued...), nil
}

// changedBy are the lines a task that goes on changes: what its run last said, or else what its rounds left.
func changedBy(live map[string]store.Lines, t store.Task, r factory.Report) store.Lines {
	n, ok := live[t.ID]
	if !ok {
		for _, f := range r.Changes {
			n.Additions += f.Additions
			n.Deletions += f.Deletions
		}
	}
	return n
}

// inQueueOrder are tasks, the oldest first, as the queue takes them: those of scheduled tasks and guards go ahead.
func inQueueOrder(tasks []store.Task) []store.Task {
	first := func(t store.Task) int {
		if t.Schedule != "" || t.Guard != "" {
			return 0
		}
		return 1
	}
	out := slices.Clone(tasks)
	slices.SortStableFunc(out, func(x, y store.Task) int { return first(x) - first(y) })
	return out
}

// queueWaits is what each task of the queue waits for, as Autostart.Look says it of those of the backlog; nothing for one
// about to start. One the queue passes over on its computer, as Store.Claim does, leaves its slot to those behind it.
func (b boardReads) queueWaits(look queue.Look, all []store.Task) (map[string]string, error) {
	paused, _, err := b.Store.Paused()
	if err != nil {
		return nil, err
	}
	places, err := b.Store.Places(b.now)
	if err != nil {
		return nil, err
	}
	free, updating, at := map[string]int{}, map[string]bool{}, map[string]store.Place{}
	for _, p := range places {
		at[p.Name] = p
		if p.Name == store.ServerMachine {
			// It runs one at least, and while it is held it is on, with no room.
			if p.Slots = max(p.Slots, 1); !p.On && !p.NoRoom {
				p.Slots = 0
			}
			p.On = true
		}
		if p.On {
			free[p.Name] = max(p.Slots-p.Running, 0)
		}
	}
	for _, sl := range look.Slots {
		updating[store.MachineKey(sl.Machine)] = sl.Updating
	}
	out := map[string]string{}
	for _, t := range inQueueOrder(all) {
		if t.State != store.Queued {
			continue
		}
		on, anew := store.MachineKey(t.Machine), outlineOf(t).NewAgent != nil
		if on == store.AnyMachine {
			for _, p := range places {
				if !p.On || !p.TakesAny(t.Source) || !p.Follows(t.RanOn, anew) {
					continue
				}
				if on = p.Name; free[on] > 0 {
					break
				}
			}
		}
		room, isOn := free[on]
		switch {
		case paused:
			out[t.ID] = queue.WaitsPaused
		case !look.Held.IsZero():
			out[t.ID] = queue.WaitsPlan
		case on == store.AnyMachine:
			out[t.ID] = queue.WaitsForAny(places, t.Source, t.RanOn, anew)
		case !isOn && !updating[on] && !at[on].Paused && !at[on].NoRoom:
			out[t.ID] = queue.WaitsMachine
		case !at[on].Takes(t.Source):
			out[t.ID] = queue.WaitsRepo
		case at[on].Paused:
			out[t.ID] = queue.WaitsResume
		case at[on].NoRoom:
			out[t.ID] = queue.WaitsRoom
		case updating[on] || !at[on].Follows(t.RanOn, anew):
			out[t.ID] = queue.WaitsUpdate
		case room == 0:
			out[t.ID] = queue.WaitsSlot
		default:
			free[on]--
		}
	}
	return out, nil
}

// waiting is what waits for the user, but for the tasks that need a person, which did not make it and are with those
// that ended.
func (b boardReads) waiting(all []store.Task) ([]boardWait, error) {
	in, err := b.readInbox(b.ctx, b.project, b.now, all, b.pulls)
	if err != nil {
		return nil, err
	}
	out := []boardWait{}
	mine := slices.DeleteFunc(append(in.waits(), in.turns()...), func(w wait) bool { return w.kind == waitTask })
	for _, work := range in.byWork(mine) {
		// A pull request is what its decisions are of.
		first := work[0]
		if i := slices.IndexFunc(work, func(w wait) bool { return w.kind == waitPull }); i > 0 && first.kind == waitDecisions {
			first = work[i]
		}
		c := b.wait(in, first)
		for _, w := range work {
			if w != first {
				also := b.wait(in, w)
				if c.Pull == nil {
					c.Pull = also.Pull
				}
				if c.Decisions == nil {
					c.Decisions = also.Decisions
				}
			}
			// A pull request's decisions wait along with it, or once it closed, when its task ended.
			if w.kind != waitDecisions && c.Task != "" {
				b.waits[c.Task] = true
			}
		}
		// What a task asks says which its pull request is, though that does not wait yet.
		if c.Pull == nil && first.kind == waitAsk {
			if read, ok := in.pullOf(c.Task); ok {
				var its boardWait
				b.pull(&its, read)
				c.Pull = its.Pull
			}
		}
		c.Project = b.projects[strings.ToLower(c.Repo)]
		out = append(out, c)
	}
	return out, nil
}

// wait is the card of one thing that waits.
func (b boardReads) wait(in inboxReads, w wait) boardWait {
	c := boardWait{Key: w.key, Kind: string(w.kind)}
	switch w.kind {
	case waitAsk:
		b.ask(&c, in.Status.Waiting[w.at].ID)
	case waitScheduled:
		t := b.byID[in.Status.Asking[w.at].ID]
		c.boardCard, c.Since = b.card(t), moment(t.Created)
	case waitProposal:
		p := in.Status.Proposals[w.at]
		c.Proposal, c.Title, c.Since = p.ID, firstLine(p.why, 120), moment(p.at)
		for _, it := range p.Items {
			if it.Kind == store.ItemNote {
				continue
			}
			if c.Repo = it.repo; it.says != "" {
				c.Title, c.More = firstLine(it.says, 120), len(p.Items)-1
			}
			break
		}
		if p.missing != nil {
			c.Title, c.More, c.Missing = firstLine(p.missing.title, 120), 0, p.missing
		}
	case waitDecisions:
		pq := in.Decisions[w.at]
		c.Title, c.Task, c.Repo, c.Since, c.Decisions = pq.Title, pq.Task, pq.Repo, moment(pq.Updated), &pq
	case waitSetup:
		sg := in.Suggestions[w.at]
		at, _ := time.Parse(time.RFC3339, sg.At)
		c.Title, c.Repo, c.Since, c.Setup = sg.Repo, sg.Repo, moment(at), sg.State
	case waitPull:
		b.pull(&c, in.Open[w.at])
	}
	return c
}

// ask is the question of a task, or the secret it lacks.
func (b boardReads) ask(c *boardWait, id string) {
	t := b.byID[id]
	r := outlineOf(t)
	c.boardCard, c.Since, c.Kind, c.Question = b.card(t), moment(t.Finished), boardQuestion, r.Question
	c.NoAgent = !mcp.GoesOn(t)
	n := changedBy(nil, t, r)
	c.Round, c.Additions, c.Deletions = len(r.Rounds), n.Additions, n.Deletions
	if r.Secret != "" {
		c.Kind, c.Secret = boardSecret, r.Secret
	}
	if d := r.Decision; d != nil {
		c.Question, c.Context, c.Recommended = d.Question, d.Context, d.Recommended
		for i, o := range d.Options {
			c.Options = append(c.Options, boardOption{Option: i + 1, Label: o.Label, Effect: o.Effect, Does: o.Do})
		}
	}
}

func (b boardReads) pull(c *boardWait, read pullRead) {
	p := b.byKey[read.Pull]
	row, counts := b.prs.waits(p)
	c.Title, c.Repo, c.Task, c.Since = p.Pull.Title, p.Repo, p.TaskID, moment(p.Pull.Created)
	c.Pull = &boardPull{Pull: read.Pull, Number: p.Pull.Number, URL: p.Pull.URL, Author: p.Pull.Author, State: read.State, Additions: read.Additions,
		Deletions: read.Deletions, HeadSHA: p.Pull.HeadSHA, Risk: riskOf(p), Counts: counts, Auto: row.Auto, Pending: row.Pending, Red: row.Red,
		WaitsTurn: read.WaitsTurn}
	if t, ok := b.byID[p.TaskID]; ok {
		c.Issue, c.IssueKind, c.Machine, c.Pull.Rounds = t.IssueRef(), t.IssueKind(), store.MachineKey(t.Machine), len(outlineOf(t).Rounds)
		c.says = b.texts.of(t.Text, true)
		c.Pull.Image = b.image(t.ID, c.Pull.Rounds)
	} else if c.Gist = b.summaryOf(p); c.Gist == "" {
		c.says = b.texts.of(openingOf(p.Pull.Body), false)
	}
}

// riskOf is the highest level of the risks the brief of a pull request found.
func riskOf(p store.Pull) string {
	var br factory.Brief
	if len(p.Brief) == 0 || json.Unmarshal(p.Brief, &br) != nil || !br.Good() {
		return ""
	}
	for _, level := range []string{"high", "medium", "low"} {
		if slices.ContainsFunc(br.Risks, func(r factory.BriefRisk) bool { return r.Level == level }) {
			return level
		}
	}
	return ""
}

// image is the first image of the evidence of a task, of its latest round that left one.
func (s *Server) image(id string, rounds int) *boardImage {
	if s.Data == "" {
		return nil
	}
	for n := rounds; n > 0; n-- {
		for _, f := range factory.KeptEvidence(factory.EvidenceDir(s.Data, id, n)) {
			if f.Kind == "image" {
				return &boardImage{Round: n, Name: f.Name, URL: fmt.Sprintf("/api/tasks/%s/evidence/%d/%s", id, n, f.Name)}
			}
		}
	}
	return nil
}

// ended is what ended today, the latest first, with the tasks that did not make it.
// What went in with a pull request ended when that merged. Which one a task goes by, h says, as in the history.
func (b boardReads) ended(today time.Time, h *historyReads) ([]boardEnded, error) {
	isEnded := func(t store.Task) bool {
		return t.State == store.Done || t.State == store.NeedsHuman || t.State == store.NotDone || t.State == store.Failed
	}
	tasks := slices.DeleteFunc(slices.Clone(b.tasks), func(t store.Task) bool { return !isEnded(t) })
	for _, p := range b.pulls {
		if p.Pull.Merged == nil || p.Pull.Merged.Before(today) || p.TaskID == "" {
			continue
		}
		if _, ok := b.byID[p.TaskID]; ok || !b.here(p.Repo) {
			continue
		}
		// It was done before, and its pull request merged since.
		if t, err := b.Store.Glance(p.TaskID); err == nil {
			if isEnded(t) {
				tasks = append(tasks, t)
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	paired, err := h.pairs(tasks, b.byKey)
	if err != nil {
		return nil, err
	}
	left, err := b.Store.FlagsWith(leftFlag)
	if err != nil {
		return nil, err
	}
	shipped := func(p store.Pull) bool { return h.shipping.Of(p) == mcp.ShippedProduction }
	out := []boardEnded{}
	add := func(c boardEnded, at time.Time) {
		if c.Ended = moment(at); c.Kind == endedFailed || !at.Before(today) {
			out = append(out, c)
		}
	}
	for _, of := range paired {
		t, p := of.task, of.pull
		card, r := b.card(t), outlineOf(t)
		c := boardEnded{boardCard: card, State: t.State, Kind: endedDone, Why: t.Error, Rounds: len(r.Rounds), Worked: int64(t.Worked / time.Second)}
		if c.Why == "" {
			c.Why = r.Why
		}
		c.WhyCode = reason.CodeOf(c.Why)
		at := t.Finished
		if name, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0]); ok && t.PRNumber != 0 {
			c.Pull, c.URL = pullKeyOf(name.String(), t.PRNumber), t.PRURL
		}
		if of.followed {
			c.Pull, c.URL, c.Gist = pullKeyOf(p.Repo, p.Pull.Number), p.Pull.URL, b.summaryOf(p)
		}
		c.changed(p, r)
		if !of.followed || t.State != store.Done {
			c.Lacks, c.Publishing = b.Tools.Lacks(t), t.Publishing
		}
		switch {
		case (c.Lacks != "" || t.State != store.Done) && left[t.ID] == endOf(t) && !of.in:
			continue
		case c.Lacks != "" && !of.in && b.has(card.Repo):
			c.Kind, c.CanGoOn, c.AfterMerge = endedFailed, mcp.GoesOn(t), of.endedAfter()
		case t.State != store.Done && !b.has(card.Repo), t.State == store.Done && b.waits[t.ID]:
			continue
		case t.State != store.Done && !of.in:
			c.Kind, c.CanGoOn, c.AfterMerge = endedFailed, mcp.GoesOn(t), of.endedAfter()
		case p.Pull.Merged != nil:
			c.Kind, at = endedMerged, *p.Pull.Merged
			if shipped(p) {
				c.Kind = endedProduction
			}
			if t.State != store.Done {
				c.Why, c.WhyCode = "", ""
			}
		case p.Pull.State == "closed":
			c.Kind = endedClosed
		case t.ReportOnly:
			c.Kind = endedReport
		}
		add(c, at)
	}
	for _, p := range b.pulls {
		if p.Pull.Merged == nil || p.TaskID != "" || !b.has(p.Repo) {
			continue
		}
		c := boardEnded{boardCard: boardCard{Title: p.Pull.Title, Repo: p.Repo, Project: b.projects[strings.ToLower(p.Repo)], Gist: b.summaryOf(p),
			says: b.texts.of(openingOf(p.Pull.Body), false)}, Kind: endedMerged, Pull: pullKeyOf(p.Repo, p.Pull.Number), URL: p.Pull.URL}
		c.changed(p, factory.Report{})
		if shipped(p) {
			c.Kind = endedProduction
		}
		add(c, *p.Pull.Merged)
	}
	slices.SortStableFunc(out, func(x, y boardEnded) int { return moments(y.Ended).Compare(moments(x.Ended)) })
	return out, nil
}

// summaryOf is what the brief of a pull request says it does, as a card has room for; none without a brief.
func (b boardReads) summaryOf(p store.Pull) string {
	var br factory.Brief
	if len(p.Brief) == 0 || json.Unmarshal(p.Brief, &br) != nil {
		return ""
	}
	return b.texts.of(br.Summary, false).gist(true, nil)
}

// changed has the card say what it changed: the files of its pull request, or else what the task's rounds left.
func (c *boardEnded) changed(p store.Pull, r factory.Report) {
	for _, f := range p.Files {
		c.Files, c.Additions, c.Deletions = c.Files+1, c.Additions+f.Additions, c.Deletions+f.Deletions
	}
	if c.Files > 0 {
		return
	}
	for _, f := range r.Changes {
		c.Files, c.Additions, c.Deletions = c.Files+1, c.Additions+f.Additions, c.Deletions+f.Deletions
	}
}

// leftFlag is where the store has the tasks that did not make it, or have no pull request, that the user left as they are,
// by their id, with the end they left them at: one that goes on and ends so again is news.
const leftFlag = "left:"

func endOf(t store.Task) string { return t.Finished.UTC().Format(time.RFC3339) }

// leaveTask takes a task that did not make it, or whose pull request could not be opened, off the board and the inbox, and
// leaves it in the history as it is.
func (s *Server) leaveTask(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Get(r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, err)
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	case s.Tools.Lacks(t) == "" && t.State != store.NeedsHuman && t.State != store.NotDone && t.State != store.Failed:
		fail(w, http.StatusConflict, fmt.Errorf("task %s did make it, and lacks no pull request", t.ID))
		return
	}
	if err := s.Store.SetFlag(leftFlag+t.ID, endOf(t)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"id": t.ID})
}

func pullKeyOf(repo string, number int) string { return fmt.Sprintf("%s#%d", repo, number) }

// outlineOf is what a list has of a task's report.
func outlineOf(t store.Task) factory.Report {
	var r factory.Report
	_ = json.Unmarshal(t.Outlined(), &r)
	return r
}

func moment(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func moments(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// boardMoves is what the board shows that changes with no change of the store's version: the day, which goes first, how
// kamar.yaml has the tasks of the backlog start and its repositories, which another process may write, what each
// running task does and its lines, and which computers are on. Another one is another board.
func (s *Server) boardMoves(now time.Time) string {
	var out strings.Builder
	if s.Config != nil {
		cfg := s.Config.Get()
		fmt.Fprint(&out, workdayOf(now, zoneOf(cfg)).Format(time.DateOnly), cfg.Autostart)
		for _, r := range cfg.Repos {
			fmt.Fprintf(&out, " %q %q", r.Source, r.InProject())
		}
	}
	live, _ := s.Store.LiveLines()
	running, _ := s.Store.RunningIDs()
	for _, id := range running {
		phase, round := "", 0
		if s.Data != "" {
			phase, round, _ = mcp.Phase(s.Data, id)
		}
		fmt.Fprint(&out, " ", id, phase, round, live[id])
	}
	rooms, _ := s.Store.NoRooms()
	for _, name := range slices.Sorted(maps.Keys(rooms)) {
		fmt.Fprint(&out, " ", name, rooms[name].Key)
	}
	machines, _ := s.Store.Machines()
	for _, m := range machines {
		_, paused, _ := s.Store.MachinePaused(m.Name, now)
		fmt.Fprint(&out, " ", m.Name, m.Online(now), m.UpdatingNow(now), paused, m.Slots)
	}
	return out.String()
}

// hearBoard tells the apps that listen of a board that moved without a change of the store's version, last being what
// boardMoves said before, empty the first time an app listens: it may have moved since that app read it, so it is told too.
// It is an event of its own: on a changed one the apps read again every list, and the lines of a task move every few seconds.
func (s *Server) hearBoard(last string) string {
	if !s.Hub.heard() {
		return last
	}
	now := s.now()
	moved := s.boardMoves(now)
	switch {
	case moved == last:
	case last != "" && s.Config != nil && !strings.HasPrefix(last, workdayOf(now, s.zone()).Format(time.DateOnly)):
		// Another day is today, and every page that goes by days says so.
		s.Hub.Publish(Event{Type: "changed"})
	default:
		s.Hub.Publish(Event{Type: "board"})
	}
	return moved
}
