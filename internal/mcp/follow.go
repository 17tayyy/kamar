package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// followSet is what an agent's session follows, and since when what new tasks may join.
type followSet struct {
	tasks, skipped          map[string]bool
	issues, repos, projects map[string]time.Time
	all                     *time.Time
}

func (s *Server) followSetOf(ctx context.Context) (followSet, error) {
	session := s.session(ctx)
	if session == "" {
		return followSet{}, errNoSession
	}
	follows, err := s.Store.Follows(session)
	if err != nil {
		return followSet{}, err
	}
	fs := followSet{tasks: map[string]bool{}, skipped: map[string]bool{},
		issues: map[string]time.Time{}, repos: map[string]time.Time{}, projects: map[string]time.Time{}}
	for _, f := range follows {
		switch f.Kind {
		case store.FollowTask:
			fs.tasks[f.Target] = true
		case store.FollowSkip:
			fs.skipped[f.Target] = true
		case store.FollowIssue:
			fs.issues[strings.ToLower(f.Target)] = f.Since
		case store.FollowRepo:
			fs.repos[strings.ToLower(f.Target)] = f.Since
		case store.FollowProject:
			fs.projects[f.Target] = f.Since
		case store.FollowAll:
			fs.all = &f.Since
		}
	}
	return fs, nil
}

var errNoSession = errors.New("this request names no session: pass this session's own id in session, or run in an agent kamar knows a session of, such as Claude Code with its CLAUDE_CODE_SESSION_ID")

// takes says whether a session that follows fs follows the task t.
func (s *Server) takes(ctx context.Context, fs followSet, t store.Task) bool {
	_, ok := s.followedSince(ctx, fs, t)
	return ok
}

// followedSince says whether a session that follows fs follows the task t, and since when: since it first followed
// something that takes t in. One it follows by its id has no date, as it hears of it however long ago it ended.
func (s *Server) followedSince(ctx context.Context, fs followSet, t store.Task) (time.Time, bool) {
	switch {
	case fs.skipped[t.ID]:
		return time.Time{}, false
	case fs.tasks[t.ID]:
		return time.Time{}, true
	}
	var since []time.Time
	add := func(at time.Time, ok bool) {
		if ok {
			since = append(since, at)
		}
	}
	if fs.all != nil {
		add(*fs.all, true)
	}
	if ref := t.IssueRef(); ref != "" {
		at, ok := fs.issues[strings.ToLower(ref)]
		add(at, ok)
	}
	if len(fs.projects) > 0 {
		at, ok := fs.projects[s.Config.Get().ProjectOf(t.Source)]
		add(at, ok)
	}
	if len(fs.repos) > 0 {
		at, ok := fs.repos[strings.ToLower(s.repoOf(ctx, t.Source))]
		add(at, ok)
	}
	if len(since) == 0 {
		return time.Time{}, false
	}
	return slices.MinFunc(since, time.Time.Compare), true
}

type followArgs struct {
	Task    string `json:"task"`
	Issue   string `json:"issue"`
	Repo    string `json:"repo"`
	Project string `json:"project"`
	All     bool   `json:"all"`
}

// target reads what to follow or unfollow: exactly one thing kamar has.
func (s *Server) target(ctx context.Context, args json.RawMessage) (store.FollowKind, string, error) {
	var a followArgs
	if err := decode(args, &a); err != nil {
		return "", "", err
	}
	named := 0
	for _, v := range []bool{a.Task != "", a.Issue != "", a.Repo != "", a.Project != "", a.All} {
		if v {
			named++
		}
	}
	if named != 1 {
		return "", "", errors.New("name exactly one of task, issue, repo, project or all")
	}
	switch {
	case a.Task != "":
		t, err := s.Store.Glance(strings.TrimSpace(a.Task))
		if err != nil {
			return "", "", err
		}
		if !s.inScope(ctx, t.Source, "") {
			return "", "", fmt.Errorf("%w: %s", store.ErrNotFound, a.Task)
		}
		return store.FollowTask, t.ID, nil
	case a.Issue != "":
		issue := strings.TrimSpace(a.Issue)
		if !issueRef.MatchString(issue) {
			return "", "", fmt.Errorf("issue is a Linear identifier, such as ENG-123, or a GitHub issue as owner/name#123, not %q", a.Issue)
		}
		return store.FollowIssue, issue, nil
	case a.Repo != "":
		r, err := s.configured(ctx, a.Repo)
		if err != nil {
			return "", "", err
		}
		return store.FollowRepo, s.repoOf(ctx, r.Source), nil
	case a.Project != "":
		names := s.Config.Get().ProjectNames()
		if !slices.Contains(names, a.Project) {
			return "", "", fmt.Errorf("kamar has no project named %q; its projects are %s", a.Project, strings.Join(names, ", "))
		}
		return store.FollowProject, a.Project, nil
	}
	return store.FollowAll, "", nil
}

func follow(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	session := s.session(ctx)
	if session == "" {
		return nil, errNoSession
	}
	kind, target, err := s.target(ctx, args)
	if err != nil {
		return nil, err
	}
	if err := s.Store.Follow(session, kind, target); err != nil {
		return nil, err
	}
	return s.followingView(ctx)
}

func unfollow(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	session := s.session(ctx)
	if session == "" {
		return nil, errNoSession
	}
	kind, target, err := s.target(ctx, args)
	if err != nil {
		return nil, err
	}
	if _, err := s.Store.Unfollow(session, kind, target); err != nil {
		return nil, err
	}
	if kind == store.FollowTask {
		fs, err := s.followSetOf(ctx)
		if err != nil {
			return nil, err
		}
		if t, err := s.Store.Glance(target); err == nil && s.takes(ctx, fs, t) {
			if err := s.Store.Follow(session, store.FollowSkip, target); err != nil {
				return nil, err
			}
		}
	}
	return s.followingView(ctx)
}

func following(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	if err := decode(args, &struct{}{}); err != nil {
		return nil, err
	}
	if s.session(ctx) == "" {
		return nil, errNoSession
	}
	return s.followingView(ctx)
}

// FollowingView is what an agent's session follows; Skipped are tasks it stopped following though it follows
// their issue, repository or project.
type FollowingView struct {
	Session  string   `json:"session"`
	Tasks    []string `json:"tasks"`
	Issues   []string `json:"issues,omitempty"`
	Repos    []string `json:"repos,omitempty"`
	Projects []string `json:"projects,omitempty"`
	All      bool     `json:"all,omitempty"`
	Skipped  []string `json:"skipped,omitempty"`
}

// Endless says whether the session follows what new tasks may join: all of them, or an issue's, a repository's or
// a project's.
func (v FollowingView) Endless() bool {
	return v.All || len(v.Issues) > 0 || len(v.Repos) > 0 || len(v.Projects) > 0
}

func (s *Server) followingView(ctx context.Context) (FollowingView, error) {
	session := s.session(ctx)
	v := FollowingView{Session: session, Tasks: []string{}}
	follows, err := s.Store.Follows(session)
	if err != nil {
		return v, err
	}
	for _, f := range follows {
		switch f.Kind {
		case store.FollowTask:
			v.Tasks = append(v.Tasks, f.Target)
		case store.FollowSkip:
			v.Skipped = append(v.Skipped, f.Target)
		case store.FollowIssue:
			v.Issues = append(v.Issues, f.Target)
		case store.FollowRepo:
			v.Repos = append(v.Repos, f.Target)
		case store.FollowProject:
			v.Projects = append(v.Projects, f.Target)
		case store.FollowAll:
			v.All = true
		}
	}
	return v, nil
}

// shortView is where a task stands, without its rounds: the gates and the reviewer of its last round.
type shortView struct {
	taskLine
	Gates   []gateView  `json:"gates,omitempty"`
	Verdict *reviewView `json:"verdict,omitempty"`
	Setup   *gateView   `json:"setup,omitempty"`
	CanGoOn bool        `json:"can_go_on,omitempty"`
	// CostUSD is what its runs cost in all, an estimate at API prices; the parts are in get_task without short.
	CostUSD float64 `json:"cost_usd,omitempty"`
}

func (s *Server) short(ctx context.Context, t store.Task) shortView {
	v := shortView{taskLine: s.taskLine(ctx, t)}
	r, ok := report(t)
	v.CanGoOn = goesOn(t, r, ok, v.PRState)
	if !ok {
		return v
	}
	// Why each round was needed only splits the cost into parts: the total needs no replies.
	v.CostUSD = metrics.CostOf(metrics.Input{Task: t}).USD
	if r.Setup != nil && !r.Setup.OK {
		v.Setup = &gateView{Name: "setup", Passed: false, TimedOut: r.Setup.TimedOut, Output: tail(r.Setup.Output, 1000)}
	}
	if len(r.Rounds) == 0 {
		return v
	}
	last := r.Judged()
	for _, g := range last.Gates {
		gv := gateView{Name: g.Gate.Name, Passed: g.OK, TimedOut: g.TimedOut, Flaky: g.Flaky, Skipped: g.Skipped, Paths: g.Gate.Paths}
		if !g.OK {
			gv.Output = tail(g.Output, 1000)
		}
		v.Gates = append(v.Gates, gv)
	}
	if rev := last.Review; rev != nil {
		v.Verdict = &reviewView{Approved: rev.Approved(), Summary: rev.Summary, Findings: rev.Findings, Problem: rev.Invalid}
		if rev.Tampered {
			v.Verdict.Problem = reason.ReviewerChanged.Text()
		}
	}
	return v
}
