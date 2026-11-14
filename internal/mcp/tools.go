package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

type tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`
	run         func(ctx context.Context, s *Server, args json.RawMessage) (any, error)
}

func object(required []string, props map[string]any) map[string]any {
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func integer(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func enum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": desc}
}

var (
	readOnly = map[string]any{"readOnlyHint": true, "openWorldHint": false}
	writes   = map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false}
	stops    = map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false}
	pushes   = map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true}
)

const (
	repoArg  = "A repository: owner/name, its name alone, or its source as kamar.yaml lists it."
	taskArg  = "The task's id, or the start of it."
	limitArg = "How many to list at most."
)

var tools = []tool{
	{
		Name:  "status",
		Title: "What is going on",
		Description: "Start here. What kamar is doing now and what needs the user: the tasks running and queued, those " +
			"that ended in the last day and how, the pull requests waiting for a merge, the latest release of each " +
			"repository, how much of the Claude plan is used, and when each repository was last read from GitHub.",
		InputSchema: object(nil, map[string]any{}),
		Annotations: readOnly,
		run:         status,
	},
	{
		Name:  "list_tasks",
		Title: "List tasks",
		Description: "The latest tasks, newest first: each with its state, repository, Linear issue, what it asked for, " +
			"its pull request and, when it stopped short, why.",
		InputSchema: object(nil, map[string]any{
			"state": enum("Only tasks in this state.", "queued", "running", "done", "not_done", "needs_human", "failed", "cancelled"),
			"repo":  str(repoArg),
			"limit": integer(limitArg + " Default 20."),
		}),
		Annotations: readOnly,
		run:         listTasks,
	},
	{
		Name:  "get_task",
		Title: "Read a task",
		Description: "A task whole: what it asked for, each round of its agent with what the agent said, the gates and " +
			"the reviewer's verdict and findings, its commits, its pull request and, when it stopped short, why.",
		InputSchema: object([]string{"id"}, map[string]any{"id": str(taskArg)}),
		Annotations: readOnly,
		run:         getTask,
	},
	{
		Name:  "add_task",
		Title: "Queue a task",
		Description: "Queue work for kamar's agents on one of its repositories, with that repository's gates; kamar " +
			"serve takes it when an agent is free. Write the task as you would for a developer who knows the code but " +
			"not the conversation: what to change, why, and how to tell it is done. Only when the user asked for this " +
			"work: each task runs agents on their Claude plan.",
		InputSchema: object([]string{"repo", "task"}, map[string]any{
			"repo": str(repoArg + " It must be one of kamar.yaml's."),
			"task": str("What to do."),
			"base": str("The branch to start from; default the one kamar.yaml gives, or the repository's default branch."),
			"pr":   map[string]any{"type": "boolean", "description": "Open a draft pull request once it is done. Default true."},
		}),
		Annotations: writes,
		run:         addTask,
	},
	{
		Name:  "cancel_task",
		Title: "Cancel or stop a task",
		Description: "Take a queued task out of the queue, or stop a running one: its agent is stopped within seconds " +
			"and the task ends cancelled, with what it did so far left in its worktree.",
		InputSchema: object([]string{"id"}, map[string]any{"id": str(taskArg)}),
		Annotations: stops,
		run:         cancelTask,
	},
	{
		Name:  "publish_task",
		Title: "Open a task's pull request",
		Description: "Push a done task's branch and open its draft pull request on GitHub, as when it did not want one " +
			"or opening it failed. It runs no agent. A task that has one already gets it back.",
		InputSchema: object([]string{"id"}, map[string]any{"id": str(taskArg)}),
		Annotations: pushes,
		run:         publishTask,
	},
	{
		Name:  "list_pulls",
		Title: "List pull requests",
		Description: "The pull requests kamar follows, everyone's and not only kamar's, the most recently updated first, each with its brief " +
			"in short: what it does, why, its high risks and what it does beyond what it was asked. The open ones are " +
			"those waiting for a merge; overlaps_with names the open ones of the same repository that touch a file it " +
			"touches. brief_status says whether the brief read its latest commit.",
		InputSchema: object(nil, map[string]any{
			"repo":  str(repoArg),
			"state": enum("Which pull requests: open (the default), merged, closed without merging, or all.", "open", "merged", "closed", "all"),
			"limit": integer(limitArg + " Default 20."),
		}),
		Annotations: readOnly,
		run:         listPulls,
	},
	{
		Name:  "get_pull",
		Title: "Read a pull request and its brief",
		Description: "A pull request whole with its brief: what it does and why, its changes by area, the choices it made " +
			"that nobody asked for, its risks, what to look at before merging, what it does beyond what it was asked and " +
			"what it mixes in; also the files it touches, the task kamar made it for, and the release that carried it.",
		InputSchema: object([]string{"number"}, map[string]any{
			"repo":   str(repoArg + " It may be left out when kamar follows one repository."),
			"number": integer("The pull request's number."),
		}),
		Annotations: readOnly,
		run:         getPull,
	},
	{
		Name:  "list_releases",
		Title: "List what reached production",
		Description: "The releases of the repositories, newest first, each with the pull requests it was the first to " +
			"carry and why each was made: what reached production, and why.",
		InputSchema: object(nil, map[string]any{
			"repo":  str(repoArg),
			"limit": integer(limitArg + " Default 10."),
		}),
		Annotations: readOnly,
		run:         listReleases,
	},
}

var byName = map[string]tool{}

func init() {
	for _, t := range tools {
		byName[t.Name] = t
	}
}

func decode(args json.RawMessage, into any) error {
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("the arguments: %v", err)
	}
	return nil
}

func limit(n, def int) int {
	switch {
	case n <= 0:
		return def
	case n > 200:
		return 200
	}
	return n
}

type taskLine struct {
	ID      string     `json:"id"`
	State   string     `json:"state"`
	Repo    string     `json:"repo"`
	Issue   string     `json:"issue,omitempty"`
	Task    string     `json:"task"`
	PR      string     `json:"pr,omitempty"`
	Created *time.Time `json:"created"`
	Started *time.Time `json:"started,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	Why     string     `json:"why,omitempty"`
}

func (s *Server) taskLine(ctx context.Context, t store.Task) taskLine {
	state := string(t.State)
	if t.State == store.Running && !t.StopAsked.IsZero() {
		state = "stopping"
	}
	l := taskLine{ID: t.ID, State: state, Repo: s.repoOf(ctx, t.Source), Issue: t.Issue, Task: clip(firstLine(t.Text), 120),
		PR: t.PRURL, Created: at(t.Created), Started: at(t.Started), Ended: at(t.Finished)}
	if t.State != store.Done {
		l.Why = t.Error
		if r, ok := report(t); ok && l.Why == "" {
			l.Why = r.Why
		}
	}
	return l
}

type statusView struct {
	Now      time.Time     `json:"now"`
	Running  []taskLine    `json:"running"`
	Queued   []taskLine    `json:"queued"`
	Ended    []taskLine    `json:"ended_last_day"`
	Pending  pendingView   `json:"pending_merge"`
	Releases []releaseLine `json:"latest_releases"`
	Plan     *planView     `json:"plan,omitempty"`
	Repos    []repoView    `json:"repos"`
}

type pendingView struct {
	Open              int        `json:"open"`
	WithoutFreshBrief int        `json:"without_fresh_brief"`
	Overlapping       int        `json:"overlapping"`
	Newest            []pullLine `json:"newest"`
}

type releaseLine struct {
	Repo  string     `json:"repo"`
	Name  string     `json:"name"`
	At    *time.Time `json:"at"`
	Pulls []int      `json:"pulls"`
}

type planView struct {
	FiveHour       int        `json:"five_hour_used_percent"`
	FiveHourResets *time.Time `json:"five_hour_resets,omitempty"`
	Week           int        `json:"week_used_percent"`
	WeekResets     *time.Time `json:"week_resets,omitempty"`
	AsOf           *time.Time `json:"as_of"`
}

type repoView struct {
	Repo   string     `json:"repo"`
	Source string     `json:"source"`
	Synced *time.Time `json:"last_read_from_github,omitempty"`
}

func status(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	if err := decode(args, &struct{}{}); err != nil {
		return nil, err
	}
	now := s.clock()
	v := statusView{Now: now.Local().Truncate(time.Second), Running: []taskLine{}, Queued: []taskLine{}, Ended: []taskLine{},
		Releases: []releaseLine{}, Repos: []repoView{}}
	tasks, err := s.Store.List(500)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		switch {
		case t.State == store.Running:
			v.Running = append(v.Running, s.taskLine(ctx, t))
		case t.State == store.Queued:
			v.Queued = append(v.Queued, s.taskLine(ctx, t))
		case !t.Finished.IsZero() && now.Sub(t.Finished) < 24*time.Hour:
			v.Ended = append(v.Ended, s.taskLine(ctx, t))
		}
	}
	slices.Reverse(v.Queued)
	open, err := s.Store.Pulls("", true, 1000)
	if err != nil {
		return nil, err
	}
	overlaps := watch.Overlaps(open)
	v.Pending.Open = len(open)
	v.Pending.Newest = []pullLine{}
	for i, p := range open {
		if briefStatus(p) != "fresh" {
			v.Pending.WithoutFreshBrief++
		}
		if len(overlaps[key(p)]) > 0 {
			v.Pending.Overlapping++
		}
		if i < 10 {
			v.Pending.Newest = append(v.Pending.Newest, pullLineOf(p, overlaps))
		}
	}
	rels, err := s.Store.Releases("", 1000)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range rels {
		if !seen[r.Repo] {
			seen[r.Repo] = true
			v.Releases = append(v.Releases, releaseLine{Repo: r.Repo, Name: r.Name, At: at(r.At), Pulls: r.Pulls})
		}
	}
	if u, read, err := s.Store.Usage(); err == nil && u.Status != "" {
		v.Plan = &planView{FiveHour: percent(u.FiveHour.Utilization), FiveHourResets: at(u.FiveHour.ResetsAt),
			Week: percent(u.SevenDay.Utilization), WeekResets: at(u.SevenDay.ResetsAt), AsOf: at(read)}
	}
	for _, r := range s.Config.Repos {
		rv := repoView{Repo: s.repoOf(ctx, r.Source), Source: r.Source}
		if synced, err := s.Store.Synced(rv.Repo); err == nil {
			rv.Synced = at(synced)
		}
		v.Repos = append(v.Repos, rv)
	}
	return v, nil
}

func listTasks(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		State string `json:"state"`
		Repo  string `json:"repo"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	tasks, err := s.Store.List(1000)
	if err != nil {
		return nil, err
	}
	out := []taskLine{}
	for _, t := range tasks {
		if len(out) == limit(a.Limit, 20) {
			break
		}
		if (a.State == "" || string(t.State) == a.State) && (a.Repo == "" || refers(a.Repo, t.Source, s.repoOf(ctx, t.Source))) {
			out = append(out, s.taskLine(ctx, t))
		}
	}
	return out, nil
}

type taskView struct {
	taskLine
	Source   string      `json:"source"`
	Base     string      `json:"base,omitempty"`
	Asked    string      `json:"asked"`
	Gates    []string    `json:"gates,omitempty"`
	WantsPR  bool        `json:"wants_pr"`
	Rounds   []roundView `json:"rounds,omitempty"`
	Commits  []string    `json:"commits,omitempty"`
	Changes  string      `json:"changes,omitempty"`
	Worktree string      `json:"worktree,omitempty"`
}

type roundView struct {
	Number           int         `json:"number"`
	AgentSaid        string      `json:"agent_said,omitempty"`
	AgentStopped     string      `json:"agent_stopped,omitempty"`
	Turns            int         `json:"turns"`
	CommittedByKamar bool        `json:"committed_by_kamar,omitempty"`
	Gates            []gateView  `json:"gates,omitempty"`
	Review           *reviewView `json:"review,omitempty"`
}

type gateView struct {
	Name     string `json:"name"`
	Passed   bool   `json:"passed"`
	TimedOut bool   `json:"timed_out,omitempty"`
	Output   string `json:"output,omitempty"`
}

type reviewView struct {
	Approved bool              `json:"approved"`
	Summary  string            `json:"summary"`
	Findings []factory.Finding `json:"findings,omitempty"`
	Problem  string            `json:"problem,omitempty"`
}

func getTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	v := taskView{taskLine: s.taskLine(ctx, t), Source: t.Source, Base: t.Base, Asked: t.Text, WantsPR: t.WantsPR}
	for _, g := range t.Gates {
		v.Gates = append(v.Gates, g.Name+": "+g.Command)
	}
	r, ok := report(t)
	if !ok {
		return v, nil
	}
	v.Commits, v.Changes, v.Worktree = r.Commits, r.DiffStat, r.Worktree.Dir
	for _, rd := range r.Rounds {
		rv := roundView{Number: rd.Number, AgentSaid: strings.TrimSpace(rd.Agent.Text), Turns: rd.Agent.Turns, CommittedByKamar: rd.CommittedBy}
		if rd.Agent.IsError {
			rv.AgentStopped = rd.Agent.Subtype
		}
		for _, g := range rd.Gates {
			gv := gateView{Name: g.Gate.Name, Passed: g.OK, TimedOut: g.TimedOut}
			if !g.OK {
				gv.Output = tail(g.Output, 2000)
			}
			rv.Gates = append(rv.Gates, gv)
		}
		if rev := rd.Review; rev != nil {
			rv.Review = &reviewView{Approved: rev.Approved(), Summary: rev.Summary, Findings: rev.Findings, Problem: rev.Invalid}
			if rev.Tampered {
				rv.Review.Problem = "the reviewer changed files, which kamar undid"
			}
		}
		v.Rounds = append(v.Rounds, rv)
	}
	return v, nil
}

func addTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo string `json:"repo"`
		Task string `json:"task"`
		Base string `json:"base"`
		PR   *bool  `json:"pr"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Task) == "" {
		return nil, errors.New("say what to do in task")
	}
	r, err := s.configured(ctx, a.Repo)
	if err != nil {
		return nil, err
	}
	base := a.Base
	if base == "" {
		base = r.Base
	}
	t, err := s.Store.Add(store.Task{Source: r.Source, Base: base, Text: strings.TrimSpace(a.Task), Gates: gates.Parse(r.Gates),
		WantsPR: a.PR == nil || *a.PR})
	if err != nil {
		return nil, err
	}
	ahead := 0
	if tasks, err := s.Store.List(1000); err == nil {
		for _, q := range tasks {
			if q.State == store.Queued && q.ID != t.ID {
				ahead++
			}
		}
	}
	return map[string]any{"id": t.ID, "state": t.State, "repo": s.repoOf(ctx, t.Source), "queued_ahead": ahead,
		"note": "kamar serve runs it when an agent is free; get_task " + t.ID + " says how it goes"}, nil
}

func cancelTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	stopping, err := s.Store.Cancel(t.ID)
	if err != nil {
		return nil, err
	}
	if stopping {
		return map[string]any{"id": t.ID, "state": "stopping", "note": "the kamar that runs it stops its agent within seconds"}, nil
	}
	return map[string]any{"id": t.ID, "state": store.Cancelled}, nil
}

func publishTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if s.Publish == nil {
		return nil, errors.New("this kamar cannot publish: it has no way to reach GitHub")
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	pr, err := s.Publish(ctx, t)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": t.ID, "pr": pr.Number, "url": pr.URL}, nil
}

type pullLine struct {
	Pull        string     `json:"pull"`
	Title       string     `json:"title"`
	Author      string     `json:"author"`
	State       string     `json:"state"`
	Created     *time.Time `json:"created"`
	Merged      *time.Time `json:"merged,omitempty"`
	URL         string     `json:"url"`
	Task        string     `json:"task,omitempty"`
	Files       int        `json:"files"`
	Overlaps    []int      `json:"overlaps_with,omitempty"`
	BriefStatus string     `json:"brief_status"`
	Brief       *briefLine `json:"brief,omitempty"`
}

type briefLine struct {
	Summary   string   `json:"summary"`
	Why       string   `json:"why"`
	HighRisks []string `json:"high_risks,omitempty"`
	Beyond    string   `json:"beyond,omitempty"`
	Mixed     string   `json:"mixed,omitempty"`
}

func pullLineOf(p store.Pull, overlaps map[string][]int) pullLine {
	l := pullLine{Pull: key(p), Title: p.Pull.Title, Author: p.Pull.Author, State: pullState(p.Pull), Created: at(p.Pull.Created),
		URL: p.Pull.URL, Task: p.TaskID, Files: len(p.Files), Overlaps: overlaps[key(p)], BriefStatus: briefStatus(p)}
	if p.Pull.Merged != nil {
		l.Merged = at(*p.Pull.Merged)
	}
	if b, ok := brief(p); ok && b.Error == "" {
		l.Brief = &briefLine{Summary: b.Summary, Why: b.Why, Beyond: b.Beyond, Mixed: b.Mixed}
		for _, r := range b.Risks {
			if r.Level == "high" {
				l.Brief.HighRisks = append(l.Brief.HighRisks, r.What)
			}
		}
	}
	return l
}

func listPulls(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo  string `json:"repo"`
		State string `json:"state"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.State == "" {
		a.State = "open"
	}
	pulls, err := s.Store.Pulls("", a.State == "open", 1000)
	if err != nil {
		return nil, err
	}
	overlaps := watch.Overlaps(pulls)
	out := []pullLine{}
	for _, p := range pulls {
		if len(out) == limit(a.Limit, 20) {
			break
		}
		state := pullState(p.Pull)
		wanted := a.State == "all" || state == a.State || (a.State == "open" && state == "draft")
		if wanted && (a.Repo == "" || refers(a.Repo, p.Repo, p.Repo)) {
			out = append(out, pullLineOf(p, overlaps))
		}
	}
	return out, nil
}

type pullView struct {
	pullLine
	Body       string        `json:"body"`
	Head       string        `json:"head"`
	Base       string        `json:"base"`
	HeadSHA    string        `json:"head_sha"`
	Touched    []github.File `json:"files_touched"`
	Brief      *briefView    `json:"brief,omitempty"`
	ReleasedIn string        `json:"released_in,omitempty"`
	ReleasedAt *time.Time    `json:"released_at,omitempty"`
}

type briefView struct {
	Summary   string                `json:"summary"`
	Why       string                `json:"why"`
	Changes   []factory.BriefChange `json:"changes,omitempty"`
	Decisions []string              `json:"decisions,omitempty"`
	Risks     []factory.BriefRisk   `json:"risks,omitempty"`
	Check     []string              `json:"check,omitempty"`
	Beyond    string                `json:"beyond,omitempty"`
	Mixed     string                `json:"mixed,omitempty"`
	Read      string                `json:"read_commit"`
	Error     string                `json:"error,omitempty"`
}

func getPull(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		Number int    `json:"number"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	all, err := s.Store.Pulls("", false, 5000)
	if err != nil {
		return nil, err
	}
	var found []store.Pull
	repos := map[string]bool{}
	for _, p := range all {
		if a.Repo == "" || refers(a.Repo, p.Repo, p.Repo) {
			repos[p.Repo] = true
			if p.Pull.Number == a.Number {
				found = append(found, p)
			}
		}
	}
	switch {
	case len(found) == 0:
		return nil, fmt.Errorf("kamar follows no pull request #%d%s", a.Number, in(a.Repo))
	case len(found) > 1:
		return nil, fmt.Errorf("more than one repository has a pull request #%d: say which in repo", a.Number)
	}
	p := found[0]
	v := pullView{pullLine: pullLineOf(p, watch.Overlaps(all)), Body: p.Pull.Body, Head: p.Pull.Head, Base: p.Pull.Base,
		HeadSHA: p.Pull.HeadSHA, Touched: p.Files}
	if b, ok := brief(p); ok {
		v.Brief = &briefView{Summary: b.Summary, Why: b.Why, Changes: b.Changes, Decisions: b.Decisions, Risks: b.Risks,
			Check: b.Check, Beyond: b.Beyond, Mixed: b.Mixed, Read: b.SHA, Error: b.Error}
	}
	if p.Pull.Merged != nil {
		rels, err := s.Store.Releases(p.Repo, 1000)
		if err != nil {
			return nil, err
		}
		for i := len(rels) - 1; i >= 0; i-- {
			if slices.Contains(rels[i].Pulls, p.Pull.Number) {
				v.ReleasedIn, v.ReleasedAt = rels[i].Name, at(rels[i].At)
				break
			}
		}
	}
	return v, nil
}

type releaseView struct {
	Repo  string         `json:"repo"`
	Name  string         `json:"name"`
	At    *time.Time     `json:"at"`
	SHA   string         `json:"sha"`
	Pulls []releasedPull `json:"pulls"`
}

type releasedPull struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	Task    string `json:"task,omitempty"`
	Summary string `json:"summary,omitempty"`
	Why     string `json:"why,omitempty"`
}

func listReleases(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo  string `json:"repo"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	rels, err := s.Store.Releases("", 5000)
	if err != nil {
		return nil, err
	}
	out := []releaseView{}
	for _, r := range rels {
		if len(out) == limit(a.Limit, 10) {
			break
		}
		if a.Repo != "" && !refers(a.Repo, r.Repo, r.Repo) {
			continue
		}
		v := releaseView{Repo: r.Repo, Name: r.Name, At: at(r.At), SHA: r.SHA, Pulls: []releasedPull{}}
		for _, n := range r.Pulls {
			rp := releasedPull{Number: n}
			if p, err := s.Store.GetPull(r.Repo, n); err == nil {
				rp.Title, rp.Author, rp.Task = p.Pull.Title, p.Pull.Author, p.TaskID
				if b, ok := brief(p); ok && b.Error == "" {
					rp.Summary, rp.Why = b.Summary, b.Why
				}
			}
			v.Pulls = append(v.Pulls, rp)
		}
		out = append(out, v)
	}
	return out, nil
}

// configured finds the repository of kamar.yaml a reference names.
func (s *Server) configured(ctx context.Context, ref string) (config.Repo, error) {
	if len(s.Config.Repos) == 0 {
		return config.Repo{}, errors.New("kamar.yaml lists no repositories: the user has to add this one there first")
	}
	var found []config.Repo
	var names []string
	for _, r := range s.Config.Repos {
		name := s.repoOf(ctx, r.Source)
		names = append(names, name)
		if refers(ref, r.Source, name) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return config.Repo{}, fmt.Errorf("%q is not one of kamar's repositories, which are %s; the user can add it to kamar.yaml", ref, strings.Join(names, ", "))
	case 1:
		return found[0], nil
	}
	return config.Repo{}, fmt.Errorf("%q names more than one of kamar's repositories: say it as owner/name", ref)
}

// repoOf is the GitHub repository a source stands for, as owner/name, or the source's name when it stands for none.
func (s *Server) repoOf(ctx context.Context, source string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.names[source]; ok {
		return n
	}
	if s.names == nil {
		s.names = map[string]string{}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n := repo.Name(source)
	if r, err := github.Upstream(ctx, source); err == nil {
		n = r.String()
	}
	s.names[source] = n
	return n
}

// refers reports whether a reference names a repository: by its source, its owner/name or its name alone.
func refers(ref, source, name string) bool {
	ref = strings.TrimSpace(ref)
	return ref != "" && (ref == source || strings.EqualFold(ref, name) || strings.EqualFold(ref, path.Base(name)) ||
		strings.EqualFold(ref, repo.Name(source)))
}

func report(t store.Task) (factory.Report, bool) {
	var r factory.Report
	return r, len(t.Report) > 0 && json.Unmarshal(t.Report, &r) == nil
}

func brief(p store.Pull) (factory.Brief, bool) {
	var b factory.Brief
	return b, len(p.Brief) > 0 && json.Unmarshal(p.Brief, &b) == nil
}

func briefStatus(p store.Pull) string {
	b, ok := brief(p)
	switch {
	case !ok:
		return "none"
	case b.Error != "":
		return "failed"
	case p.Stale():
		return "stale"
	}
	return "fresh"
}

func pullState(p github.Pull) string {
	switch {
	case p.Merged != nil:
		return "merged"
	case p.Open() && p.Draft:
		return "draft"
	case p.Open():
		return "open"
	}
	return "closed"
}

func key(p store.Pull) string { return fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number) }

func in(repo string) string {
	if repo == "" {
		return ""
	}
	return " in " + repo
}

func at(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	l := t.Local().Truncate(time.Second)
	return &l
}

func percent(f float64) int { return int(f*100 + 0.5) }

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
