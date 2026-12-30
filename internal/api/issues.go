package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// The issues page lists what the user might hand to kamar: the issues kept in kamar itself, the open ones of the project's
// repositories on GitHub, and the open issues in Linear assigned to them or, in the teams of kamar.yaml, to nobody, each with its task, if it has one; and it makes a task of one.

type issueView struct {
	// Kind is the source the issue is in: kamar, github or linear.
	Kind      string `json:"kind"`
	Ref       string `json:"ref"`
	Title     string `json:"title"`
	Body      string `json:"body,omitempty"`
	State     string `json:"state"`
	StateType string `json:"state_type,omitempty"`
	URL       string `json:"url"`
	Where     string `json:"where"`
	Project   string `json:"project,omitempty"`
	// Parent is the issue it is a part of.
	Parent *boardRef `json:"parent,omitempty"`
	// Creator is who opened the issue: its author on GitHub, its creator in Linear.
	Creator       string     `json:"creator,omitempty"`
	Assignee      string     `json:"assignee,omitempty"`
	Labels        []string   `json:"labels,omitempty"`
	Priority      int        `json:"priority,omitempty"`
	PriorityLabel string     `json:"priority_label,omitempty"`
	Created       *time.Time `json:"created,omitempty"`
	Updated       time.Time  `json:"updated"`
	Repo          string     `json:"repo,omitempty"`
	Task          *issueTask `json:"task,omitempty"`
	// Handed says the issue carries the label that hands it to kamar, which then writes on it how its task goes.
	Handed bool `json:"handed,omitempty"`
}

type issueTask struct {
	ID    string      `json:"id"`
	State store.State `json:"state"`
}

type sourceState struct {
	State   string `json:"state"`
	Problem string `json:"problem,omitempty"`
}

// linearIdentifier is what a Linear issue is called, such as ENG-123.
var linearIdentifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-[0-9]+$`)

// The issues are kept in kamar's store and read again in the background a minute after they were read, so that the
// page opens at once and Linear and GitHub are not asked each time it reloads.
const issuesFresh = time.Minute

// issueBodyMost is how much of each issue's body the list gives: the web shows it in the issue's dialog. The issue
// asked for whole, the one about to be read, comes with all of it.
const issueBodyMost = 6000

// linearTeams are the Linear teams kamar.yaml ties to its repositories, by key.
func linearTeams(cfg config.Config) []string {
	var teams []string
	for _, rp := range cfg.Repos {
		if t := strings.ToUpper(strings.TrimSpace(rp.LinearTeam())); t != "" && !slices.Contains(teams, t) {
			teams = append(teams, t)
		}
	}
	slices.Sort(teams)
	return teams
}

// linearKey is where kamar keeps the Linear issues it read for those teams, so that a change of teams reads them anew.
func linearKey(cfg config.Config) string {
	return "issues:linear:" + strings.Join(linearTeams(cfg), ",")
}

// linearQueue are the open Linear issues the user could take, as kamar last read them: of the teams kamar.yaml ties to
// its repositories, those assigned to the user or to nobody; with no team there, those assigned to the user. The ones
// assigned to someone else are that person's to do.
func (s *Server) linearQueue(ctx context.Context, c linear.Client, cfg config.Config, keep reader) ([]linear.Issue, error) {
	teams := linearTeams(cfg)
	raw, err := keep(ctx, linearKey(cfg), issuesFresh, func(ctx context.Context) ([]byte, error) {
		issues, err := c.Queue(ctx, teams)
		if err != nil {
			return nil, err
		}
		return json.Marshal(issues)
	})
	if err != nil {
		return nil, err
	}
	var issues []linear.Issue
	return issues, json.Unmarshal(raw, &issues)
}

// githubIssues are the open issues of a repository on GitHub, as kamar last read them.
func (s *Server) githubIssues(ctx context.Context, g *GitHubIssues, r config.Repo, keep reader) ([]github.Issue, error) {
	raw, err := keep(ctx, "issues:github:"+r.Source, issuesFresh, func(ctx context.Context) ([]byte, error) {
		_, _, issues, err := g.issues(ctx, r)
		if err != nil {
			return nil, err
		}
		return json.Marshal(issues)
	})
	if err != nil {
		return nil, err
	}
	var issues []github.Issue
	return issues, json.Unmarshal(raw, &issues)
}

// repoName is how the apps name a repository: owner/name on GitHub, or its folder's name.
func repoName(ctx context.Context, source string) string {
	if r, err := github.Upstream(ctx, source); err == nil {
		return r.String()
	}
	return repo.Name(source)
}

func (s *Server) listIssues(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	reply(w, http.StatusOK, s.issueList(r.Context(), q.Get("project"), q.Get("whole")))
}

// Issues are the open issues of kamar's repositories, of a project's when one is named, from GitHub and Linear,
// newest first, each with the task kamar has for it, as kamar's tools give them to a Claude Code session. The one
// whose reference is whole comes with all its body; the rest, with its first issueBodyMost characters.
func (s *Server) Issues(ctx context.Context, project, whole string) (any, error) {
	return s.issueList(ctx, project, whole), nil
}

func (s *Server) issueList(ctx context.Context, project, whole string) map[string]any {
	l := s.openIssues(ctx, project, whole, s.keep)
	for k := range l.issues {
		if l.issues[k].Kind == kindOwn {
			continue
		}
		if t, ok, err := s.Store.ForIssue(l.issues[k].Ref); err == nil && ok {
			l.issues[k].Task = &issueTask{ID: t.ID, State: t.State}
		}
	}
	return map[string]any{"issues": l.issues, "github": l.github, "linear": l.linear, "repos": l.repos}
}

// openList are the open issues, newest first, how reading each of their sources went, and the repositories they are of.
type openList struct {
	issues         []issueView
	github, linear sourceState
	repos          []string
}

// onTheBoard as whole has openIssues leave out the issues of kamar's own, which the board already has. The bodies are whole:
// the board gives only a few words of each.
const onTheBoard = "\x00board"

// openIssues are the issues of issueList, each source read with keep, without the tasks of those of GitHub and Linear.
func (s *Server) openIssues(ctx context.Context, project, whole string, keep reader) openList {
	body := func(ref, text string) string {
		if whole == onTheBoard || whole != "" && strings.EqualFold(ref, strings.TrimSpace(whole)) {
			return text
		}
		return clip(text, issueBodyMost)
	}
	cfg := s.Config.Get()
	repos := cfg.ReposOf(project)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	names, onGitHub := map[string]string{}, map[string]bool{}
	shown := []string{}
	for _, rp := range repos {
		names[rp.Source] = repo.Name(rp.Source)
		if u, err := github.Upstream(ctx, rp.Source); err == nil {
			names[rp.Source], onGitHub[rp.Source] = u.String(), true
		}
		shown = append(shown, names[rp.Source])
	}
	out := []issueView{}

	gh := sourceState{State: "none"}
	if g, ok := s.Sources["issue"].(*GitHubIssues); ok && g.Ready() {
		type read struct {
			r      config.Repo
			issues []github.Issue
			err    error
		}
		got := make([]read, len(repos))
		var wg sync.WaitGroup
		tried := 0
		for k, rp := range repos {
			if !onGitHub[rp.Source] || rp.Issues == config.IssuesLinear {
				continue
			}
			tried++
			wg.Add(1)
			go func() {
				defer wg.Done()
				issues, err := s.githubIssues(ctx, g, rp, keep)
				got[k] = read{rp, issues, err}
			}()
		}
		wg.Wait()
		gh.State = "ok"
		failed := 0
		for _, rd := range got {
			if errors.Is(rd.err, errReading) {
				gh.State = "reading"
				continue
			}
			if rd.err != nil {
				failed++
				gh.Problem = rd.err.Error()
				continue
			}
			for _, i := range rd.issues {
				gr := names[rd.r.Source]
				ref := fmt.Sprintf("%s#%d", gr, i.Number)
				out = append(out, issueView{Kind: kindGitHub, Ref: ref, Title: i.Title, Body: body(ref, i.Body),
					State: i.State, URL: i.URL, Where: gr, Creator: i.Author, Assignee: strings.Join(i.Assignees, ", "),
					Labels: i.Labels, Created: moment(i.Created), Updated: i.Updated, Repo: names[rd.r.Source]})
			}
		}
		if failed > 0 && failed == tried {
			gh.State = "error"
		}
	}

	ln := sourceState{State: "none"}
	// Linear is left out once every repository here says its issues come from GitHub.
	if l, ok := s.Sources["linear"].(LinearIssues); ok && l.Ready() && config.AnyFromLinear(repos) {
		c, err := l.client()
		var issues []linear.Issue
		if err == nil {
			issues, err = s.linearQueue(ctx, c, cfg, keep)
		}
		if errors.Is(err, errReading) {
			ln.State = "reading"
		} else if err != nil {
			ln = sourceState{State: "error", Problem: err.Error()}
		} else {
			ln.State = "ok"
			mapped, here := map[string]bool{}, map[string]bool{}
			for _, rp := range cfg.Repos {
				if t := strings.ToUpper(rp.LinearTeam()); t != "" {
					mapped[t] = true
					if project == "" || rp.InProject() == project {
						here[t] = true
					}
				}
			}
			for _, i := range issues {
				// Within a project, an issue shows when one of its repositories takes the issue's team, or when
				// kamar.yaml ties no team to any repository, and kamar cannot tell.
				if project != "" && len(mapped) > 0 && !here[strings.ToUpper(i.Team)] {
					continue
				}
				v := linearView(i, cfg)
				v.Body = body(i.Identifier, i.Description)
				if rp := s.linearRepo(i, repos); rp != nil {
					v.Repo = repoName(ctx, rp.Source)
				}
				out = append(out, v)
			}
		}
	}

	if whole == onTheBoard {
		return openList{issues: out, github: gh, linear: ln, repos: shown}
	}
	own, err := s.ownIssues()
	if err != nil {
		log.Printf("reading the issues of kamar's own: %v", err)
	}
	for _, i := range own {
		if i.State != store.IssueOpen && i.State != store.IssueRunning || project != "" && i.Project != project {
			continue
		}
		v := s.ownView(ctx, i)
		v.Body = body(i.Ref, v.Body)
		out = append(out, v)
	}

	slices.SortStableFunc(out, func(a, b issueView) int { return b.Updated.Compare(a.Updated) })
	return openList{issues: out, github: gh, linear: ln, repos: shown}
}

func linearTaker(cfg *config.Live) *intake.Linear { return &intake.Linear{Config: cfg} }

// linearRepo is the repository an issue of Linear goes to: the one kamar.yaml says, or the only one of repos; nil when
// kamar cannot tell.
func (s *Server) linearRepo(i linear.Issue, repos []config.Repo) *config.Repo {
	if rp := linearTaker(s.Config).RepoFor(i); rp != nil {
		return rp
	}
	if len(repos) == 1 {
		return &repos[0]
	}
	return nil
}

// linearView is an issue of Linear without its body and its repository.
func linearView(i linear.Issue, cfg config.Config) issueView {
	v := issueView{Kind: kindLinear, Ref: i.Identifier, Title: i.Title, State: i.State, StateType: i.StateType, URL: i.URL, Where: i.Team, Project: i.Project, Creator: i.Creator,
		Assignee: i.Assignee, Labels: i.Labels, Priority: i.Priority, PriorityLabel: i.PriorityLabel, Created: moment(i.Created), Updated: i.Updated,
		Handed: cfg.Linear.Label != "" && i.HasLabel(cfg.Linear.Label)}
	if i.Parent != "" {
		v.Parent = &boardRef{Issue: i.Parent, Title: i.ParentTitle}
	}
	return v
}

// takeIssue makes a task of an issue, on the repository the user picked or the one the issue belongs to: queued when
// they start it, or else in the backlog. The task's pull request names the issue, which links it there.
func (s *Server) takeIssue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ref string `json:"ref"`
		// Kind says the source of a reference that reads the same in two: without it, one of kamar's own goes first.
		Kind    string  `json:"kind"`
		Repo    string  `json:"repo"`
		Start   bool    `json:"start"`
		Machine *string `json:"machine"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	in.Ref = strings.TrimSpace(in.Ref)
	if in.Kind == kindOwn || in.Kind == "" && s.Store.IsOwn(in.Ref) {
		if !in.Start {
			fail(w, http.StatusBadRequest, fmt.Errorf("%s is kept in kamar, and has no task until it starts", in.Ref))
			return
		}
		s.startOwn(w, r, in.Ref, in.Repo, in.Machine)
		return
	}
	machine, chosen := s.Config.Get().Machine, false
	if in.Machine != nil && s.Tools != nil {
		m, err := s.Tools.Machine(*in.Machine)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		machine, chosen = m, true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var t store.Task
	var err error
	if name, num, ok := strings.Cut(in.Ref, "#"); ok {
		t, err = s.takeGitHubIssue(ctx, name, num, in.Repo, in.Start, machine, chosen)
	} else if linearIdentifier.MatchString(in.Ref) {
		t, err = s.takeLinearIssue(ctx, in.Ref, in.Repo, in.Start, machine, chosen)
	} else {
		err = errors.New("say which issue: owner/name#123 on GitHub, or ENG-123 in Linear")
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	out := map[string]any{"id": t.ID, "state": t.State}
	if in.Start {
		overlaps, err := watch.OverlapsAtStart(s.Store, repoName(ctx, t.Source), t)
		sayOverlaps(out, overlaps, err)
	}
	reply(w, http.StatusOK, out)
}

// sayOverlaps adds to the answer to starting a task the other work on the files it is to touch, if any. It starts all
// the same when that could not be read.
func sayOverlaps(out map[string]any, overlaps []factory.Overlap, err error) {
	if err == nil && len(overlaps) > 0 {
		out["overlaps"] = overlaps
	}
}

// configuredRepo is the repository of kamar's the apps call name, or the one at source when name is empty.
func (s *Server) configuredRepo(ctx context.Context, name, source string) (config.Repo, bool) {
	for _, rp := range s.Config.Get().Repos {
		if (name != "" && strings.EqualFold(repoName(ctx, rp.Source), name)) || (name == "" && rp.Source == source) {
			return rp, true
		}
	}
	return config.Repo{}, false
}

func (s *Server) takeGitHubIssue(ctx context.Context, name, num, to string, start bool, machine string, chosen bool) (store.Task, error) {
	n, err := strconv.Atoi(num)
	g, ok := s.Sources["issue"].(*GitHubIssues)
	if err != nil || !ok {
		return store.Task{}, errors.New("an issue on GitHub is owner/name#123, and kamar needs GitHub connected to read it")
	}
	var from config.Repo
	var gr github.Repo
	var c github.Client
	found := false
	for _, rp := range s.Config.Get().Repos {
		if gr, c, err = g.Access(ctx, rp.Source); err == nil && strings.EqualFold(gr.String(), name) {
			from, found = rp, true
			break
		}
	}
	if !found {
		return store.Task{}, fmt.Errorf("%s is not one of kamar's repositories", name)
	}
	i, err := c.Issue(ctx, gr, n)
	if err != nil {
		return store.Task{}, err
	}
	target := from
	if to != "" {
		if target, ok = s.configuredRepo(ctx, to, ""); !ok {
			return store.Task{}, fmt.Errorf("%s is not one of kamar's repositories", to)
		}
	}
	ref := fmt.Sprintf("%s#%d", gr, i.Number)
	if machine, err = s.Store.PlaceFor(machine, chosen, target.Source); err != nil {
		return store.Task{}, err
	}
	return s.Store.Add(store.Task{Issue: ref, Source: target.Source, Base: target.Base, Text: intake.GitHubText(i), Gates: gates.Parse(target.Gates), WantsPR: true,
		Machine: machine, Placed: true, State: map[bool]store.State{true: store.Queued, false: store.Backlog}[start]})
}

func (s *Server) takeLinearIssue(ctx context.Context, ref, to string, start bool, machine string, chosen bool) (store.Task, error) {
	l, ok := s.Sources["linear"].(LinearIssues)
	if !ok || !l.Ready() {
		return store.Task{}, errors.New("connect Linear in kamar's settings first")
	}
	c, err := l.client()
	if err != nil {
		return store.Task{}, err
	}
	i, err := c.Issue(ctx, ref)
	if err != nil {
		return store.Task{}, err
	}
	if !strings.EqualFold(i.Identifier, ref) {
		return store.Task{}, fmt.Errorf("Linear did not give the issue %s", ref)
	}
	taker := &intake.Linear{Client: c, Store: s.Store, Config: s.Config}
	var target config.Repo
	switch {
	case to != "":
		if target, ok = s.configuredRepo(ctx, to, ""); !ok {
			return store.Task{}, fmt.Errorf("%s is not one of kamar's repositories", to)
		}
	case taker.RepoFor(i) != nil:
		target = *taker.RepoFor(i)
	default:
		return store.Task{}, errors.New("say which repository the task goes to")
	}
	if machine, err = s.Store.PlaceFor(machine, chosen, target.Source); err != nil {
		return store.Task{}, err
	}
	t, err := taker.TakeOn(ctx, i, target, start, machine)
	s.stale(linearKey(s.Config.Get()))
	return t, err
}
