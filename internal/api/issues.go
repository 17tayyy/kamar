package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// The issues page lists what the user might hand to kamar: the open issues of the project's repositories on GitHub,
// and the open issues assigned to them in Linear, each with its task, if it has one; and it makes a task of one.

type issueView struct {
	Kind          string     `json:"kind"`
	Ref           string     `json:"ref"`
	Title         string     `json:"title"`
	Body          string     `json:"body,omitempty"`
	State         string     `json:"state"`
	StateType     string     `json:"state_type,omitempty"`
	URL           string     `json:"url"`
	Where         string     `json:"where"`
	Project       string     `json:"project,omitempty"`
	Author        string     `json:"author,omitempty"`
	Assignee      string     `json:"assignee,omitempty"`
	Labels        []string   `json:"labels,omitempty"`
	Priority      int        `json:"priority,omitempty"`
	PriorityLabel string     `json:"priority_label,omitempty"`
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

// mine keeps the Linear issues assigned to the user for a minute, so that the page, which reloads whenever anything
// changes, does not ask Linear each time.
type mine struct {
	mu     sync.Mutex
	at     time.Time
	issues []linear.Issue
}

func (m *mine) get(ctx context.Context, c linear.Client) ([]linear.Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.issues != nil && time.Since(m.at) < time.Minute {
		return m.issues, nil
	}
	issues, err := c.Open(ctx, nil, "", 100)
	if err != nil {
		return nil, err
	}
	m.issues, m.at = issues, time.Now()
	return issues, nil
}

func (m *mine) forget() {
	m.mu.Lock()
	m.issues = nil
	m.mu.Unlock()
}

// repoName is how the apps name a repository: owner/name on GitHub, or its folder's name.
func repoName(ctx context.Context, source string) string {
	if r, err := github.Upstream(ctx, source); err == nil {
		return r.String()
	}
	return repo.Name(source)
}

func (s *Server) listIssues(w http.ResponseWriter, r *http.Request) {
	cfg := s.Config.Get()
	project := r.URL.Query().Get("project")
	repos := cfg.ReposOf(project)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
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
			gr     github.Repo
			issues []github.Issue
			err    error
		}
		got := make([]read, len(repos))
		var wg sync.WaitGroup
		tried := 0
		for k, rp := range repos {
			if !onGitHub[rp.Source] {
				continue
			}
			tried++
			wg.Add(1)
			go func() {
				defer wg.Done()
				gr, _, issues, err := g.issues(ctx, rp)
				got[k] = read{rp, gr, issues, err}
			}()
		}
		wg.Wait()
		gh.State = "ok"
		failed := 0
		for _, rd := range got {
			if rd.err != nil {
				failed++
				gh.Problem = rd.err.Error()
				continue
			}
			for _, i := range rd.issues {
				out = append(out, issueView{Kind: "github", Ref: fmt.Sprintf("%s#%d", rd.gr, i.Number), Title: i.Title, Body: clip(i.Body, 6000),
					State: i.State, URL: i.URL, Where: rd.gr.String(), Author: i.Author, Assignee: strings.Join(i.Assignees, ", "),
					Labels: i.Labels, Updated: i.Updated, Repo: names[rd.r.Source]})
			}
		}
		if failed > 0 && failed == tried {
			gh.State = "error"
		}
	}

	ln := sourceState{State: "none"}
	if l, ok := s.Sources["linear"].(LinearIssues); ok && l.Ready() {
		c, err := l.client()
		var issues []linear.Issue
		if err == nil {
			issues, err = s.linearMine.get(ctx, c)
		}
		if err != nil {
			ln = sourceState{State: "error", Problem: err.Error()}
		} else {
			ln.State = "ok"
			mapped, here := map[string]bool{}, map[string]bool{}
			for _, rp := range cfg.Repos {
				if t := strings.ToUpper(rp.Linear.Team); t != "" {
					mapped[t] = true
					if project == "" || rp.InProject() == project {
						here[t] = true
					}
				}
			}
			taker := &intake.Linear{Config: s.Config}
			for _, i := range issues {
				// Within a project, an issue shows when one of its repositories takes the issue's team, or when
				// kamar.yaml ties no team to any repository, and kamar cannot tell.
				if project != "" && len(mapped) > 0 && !here[strings.ToUpper(i.Team)] {
					continue
				}
				v := issueView{Kind: "linear", Ref: i.Identifier, Title: i.Title, Body: clip(i.Description, 6000), State: i.State,
					StateType: i.StateType, URL: i.URL, Where: i.Team, Assignee: i.Assignee, Labels: i.Labels, Priority: i.Priority,
					PriorityLabel: i.PriorityLabel, Updated: i.Updated, Handed: cfg.Linear.Label != "" && i.HasLabel(cfg.Linear.Label)}
				v.Project = i.Project
				if rp := taker.RepoFor(i); rp != nil {
					v.Repo = repoName(ctx, rp.Source)
				} else if len(repos) == 1 {
					v.Repo = shown[0]
				}
				out = append(out, v)
			}
		}
	}

	for k := range out {
		if t, ok, err := s.Store.ForIssue(out[k].Ref); err == nil && ok {
			out[k].Task = &issueTask{ID: t.ID, State: t.State}
		}
	}
	slices.SortStableFunc(out, func(a, b issueView) int { return b.Updated.Compare(a.Updated) })
	reply(w, http.StatusOK, map[string]any{"issues": out, "github": gh, "linear": ln, "repos": shown})
}

// takeIssue makes a task of an issue, on the repository the user picked or the one the issue belongs to: queued when
// they start it, or else in the backlog. The task's pull request names the issue, which links it there.
func (s *Server) takeIssue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ref     string  `json:"ref"`
		Repo    string  `json:"repo"`
		Start   bool    `json:"start"`
		Machine *string `json:"machine"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	in.Ref = strings.TrimSpace(in.Ref)
	machine := s.Config.Get().Machine
	if in.Machine != nil && s.Tools != nil {
		m, err := s.Tools.Machine(*in.Machine)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		machine = m
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var t store.Task
	var err error
	if name, num, ok := strings.Cut(in.Ref, "#"); ok {
		t, err = s.takeGitHubIssue(ctx, name, num, in.Repo, in.Start, machine)
	} else if linearIdentifier.MatchString(in.Ref) {
		t, err = s.takeLinearIssue(ctx, in.Ref, in.Repo, in.Start, machine)
	} else {
		err = errors.New("say which issue: owner/name#123 on GitHub, or ENG-123 in Linear")
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"id": t.ID, "state": t.State})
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

func (s *Server) takeGitHubIssue(ctx context.Context, name, num, to string, start bool, machine string) (store.Task, error) {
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
	text := strings.TrimSpace(i.Title)
	if b := strings.TrimSpace(i.Body); b != "" {
		text += "\n\n" + b
	}
	text += "\n\nFixes " + ref
	return s.Store.Add(store.Task{Issue: ref, Source: target.Source, Base: target.Base, Text: text, Gates: gates.Parse(target.Gates), WantsPR: true,
		Machine: machine, State: map[bool]store.State{true: store.Queued, false: store.Backlog}[start]})
}

func (s *Server) takeLinearIssue(ctx context.Context, ref, to string, start bool, machine string) (store.Task, error) {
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
	t, err := taker.TakeOn(ctx, i, target, start, machine)
	s.linearMine.forget()
	return t, err
}
