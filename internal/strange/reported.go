package strange

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/store"
)

// Reported proposes, once a task that ends with its report is done, the issues its report proposes, each an item the
// user approves or not in the Inbox: none is created before. An issue goes where those of the task's repository come
// from, its team in Linear or the repository itself on GitHub, unless it names another team of Linear. When the task
// ran again, an earlier proposal of its issues that still waits is superseded, by the new one or, when the new report
// proposes none, by nothing.
func (s *Strange) Reported(ctx context.Context, id string) {
	t, err := s.Store.Get(id)
	if err != nil || !t.ReportOnly || t.State != store.Done || len(t.Report) == 0 {
		return
	}
	var r struct {
		Issues []struct {
			Title  string
			Body   string
			Team   string
			Labels []string
		}
	}
	if json.Unmarshal(t.Report, &r) != nil {
		return
	}
	var rp config.Repo
	for _, c := range s.Config.Get().Repos {
		if c.Source == t.Source {
			rp = c
		}
	}
	onGitHub := ""
	if gr, err := github.Upstream(ctx, t.Source); err == nil && rp.IssuesFrom() == config.IssuesGitHub {
		onGitHub = gr.String()
	}
	var items []store.Item
	places := []string{}
	for _, d := range r.Issues {
		it := store.Item{Kind: store.ItemIssue, Target: t.ID, Title: d.Title, Body: d.Body, Labels: d.Labels}
		place := "Linear"
		// A team the report names counts unless the user chose GitHub, or has no Linear.
		if onGitHub != "" && (d.Team == "" || rp.Issues == config.IssuesGitHub || s.linearKey() == "") {
			it.Repo, it.Source, place = onGitHub, t.Source, "GitHub ("+onGitHub+")"
		} else if it.Team = strings.ToUpper(d.Team); it.Team == "" {
			it.Team = rp.LinearTeam()
		}
		if !slices.Contains(places, place) {
			places = append(places, place)
		}
		items = append(items, it)
	}
	earlier := s.issuesWaiting(t.ID)
	if len(items) == 0 {
		for _, e := range earlier {
			_ = s.Store.Decide(e, store.Superseded)
		}
		return
	}
	open := onGitHub != "" && slices.ContainsFunc(items, func(it store.Item) bool { return it.Repo != "" }) && s.readByAnyone(ctx, rp, t.Source)
	for i := range items {
		items[i].Public = open && items[i].Repo != ""
	}
	why := fmt.Sprintf("Issues of %s the report of task %s (%s) proposes.", strings.Join(places, " and "), t.ID, clip(firstLine(t.Text), 80))
	if open {
		why += fmt.Sprintf(" %s is public: anyone will be able to read those created there.", onGitHub)
	}
	if s.speaksSpanish() {
		why = fmt.Sprintf("Issues de %s que propone el informe del trabajo %s (%s).", strings.Join(places, " y "), t.ID, clip(firstLine(t.Text), 80))
		if open {
			why += fmt.Sprintf(" %s es público: cualquiera podrá leer las que se creen ahí.", onGitHub)
		}
	}
	p, err := s.Store.Propose(store.Proposal{Why: why, Items: items})
	if err != nil {
		return
	}
	for _, e := range earlier {
		if e != p.ID {
			_ = s.Store.Supersede(e, p.ID)
		}
	}
}

// readByAnyone says whether anyone can read the issues of a repository on GitHub, as factory.WritesPublic decides.
func (s *Strange) readByAnyone(ctx context.Context, rp config.Repo, source string) bool {
	return factory.WritesPublic(rp.Public, func() (bool, error) {
		if s.GitHub == nil {
			return false, errors.New("this kamar has no access to GitHub")
		}
		r, c, err := s.GitHub(ctx, source)
		if err != nil {
			return false, err
		}
		return c.Public(ctx, r)
	})
}

// issuesWaiting are the pending proposals of the issues of a task's report.
func (s *Strange) issuesWaiting(task string) []string {
	ps, err := s.Store.Proposals("", true, 1000)
	if err != nil {
		return nil
	}
	var ids []string
	for _, p := range ps {
		if slices.ContainsFunc(p.Items, func(it store.Item) bool { return it.Kind == store.ItemIssue && it.Target == task }) {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// linearKey is the key to reach Linear with, or empty when this kamar has none.
func (s *Strange) linearKey() string {
	if s.LinearKey == nil {
		return ""
	}
	key, err := s.LinearKey()
	if err != nil {
		return ""
	}
	return key
}

// CreateIssues creates the issues of a decided proposal that wait for it, and keeps each as soon as it is there. It
// takes one before it asks for it, so that nobody else does too. Once ctx is over it ends the one it has, and the others
// go on waiting, for ResumeIssues.
func (s *Strange) CreateIssues(ctx context.Context, p store.Proposal) (store.Proposal, error) {
	for i := range p.Items {
		if ctx.Err() != nil {
			return p, nil
		}
		if m := p.Items[i].Made; m == nil || m.State != store.IssueWaits {
			continue
		}
		at := fmt.Sprintf("%s:%d", p.ID, i)
		s.creating.Store(at, true)
		now, took, err := s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool {
			if it.Made == nil || it.Made.State != store.IssueWaits {
				return false
			}
			it.Made = &store.IssueMade{State: store.IssueCreating}
			return true
		})
		if err == nil && took {
			made, url := s.createIssue(context.WithoutCancel(ctx), now.Items[i])
			now, _, err = s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool {
				it.Made, it.URL, it.Outcome = &made, url, outcomeOf(made)
				return true
			})
		}
		s.creating.Delete(at)
		if err != nil {
			return p, err
		}
		p = now
	}
	return p, nil
}

// RetryIssues creates again the issues of an approved proposal that were not created: those numbered in items, counting
// from 1, or, with none, all but those whose answer was lost, which may be there and only the user has created again.
func (s *Strange) RetryIssues(ctx context.Context, id string, items []int) (store.Proposal, error) {
	p, err := s.WaitAgain(id, items)
	if err != nil {
		return p, err
	}
	return s.CreateIssues(context.WithoutCancel(ctx), p)
}

// WaitAgain has the issues RetryIssues creates again wait for CreateIssues.
func (s *Strange) WaitAgain(id string, items []int) (store.Proposal, error) {
	p, err := s.Store.GetProposal(id)
	if err != nil {
		return p, err
	}
	for _, n := range items {
		if n < 1 || n > len(p.Items) {
			return p, fmt.Errorf("proposal %s has items 1 to %d, not %d", p.ID, len(p.Items), n)
		}
	}
	for i := range p.Items {
		named := slices.Contains(items, i+1)
		if !named && len(items) > 0 {
			continue
		}
		if p, _, err = s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool {
			if it.Made == nil || it.Made.State != store.IssueFailed && !(named && it.Made.State == store.IssueUnsure) {
				return false
			}
			it.Made, it.Outcome = &store.IssueMade{State: store.IssueWaits}, ""
			return true
		}); err != nil {
			return p, err
		}
	}
	return p, nil
}

// ResumeIssues goes on with the issues a kamar that stopped halfway left: it creates those it had not asked for yet, and
// leaves for the user the one it was creating, which may be there.
func (s *Strange) ResumeIssues(ctx context.Context) error {
	ps, err := s.Store.CreatingIssues()
	if err != nil {
		return err
	}
	for _, p := range ps {
		for i := range p.Items {
			if _, mine := s.creating.Load(fmt.Sprintf("%s:%d", p.ID, i)); mine {
				continue
			}
			if p, _, err = s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool {
				if it.Made == nil || it.Made.State != store.IssueCreating {
					return false
				}
				it.Made = &store.IssueMade{State: store.IssueUnsure}
				it.Outcome = outcomeOf(*it.Made)
				return true
			}); err != nil {
				return err
			}
		}
		if _, err := s.CreateIssues(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// outcomeOf says in words how creating an issue went, for a terminal and the tools.
func outcomeOf(m store.IssueMade) string {
	switch {
	case m.State == store.IssueCreated && len(m.Missing) > 0:
		return "created " + m.Ref + ", without the labels it could not have: " + strings.Join(m.Missing, ", ")
	case m.State == store.IssueCreated:
		return "created " + m.Ref
	case m.State == store.IssueUnsure && m.Detail == "":
		return "maybe created: kamar stopped before it had an answer"
	case m.State == store.IssueUnsure:
		return "maybe created: the answer was lost: " + m.Detail
	}
	return "not created: " + m.Detail
}

// notCreated is why an issue was not created, as err says it.
func notCreated(err error) store.IssueMade {
	m := store.IssueMade{State: store.IssueFailed, Why: store.IssueRefused, Detail: err.Error()}
	switch {
	case errors.As(err, new(network.Unsure)):
		m.State, m.Why = store.IssueUnsure, ""
	case errors.Is(err, linear.ErrNoTeam):
		m.Why = store.IssueNoSuchTeam
	case errors.Is(err, github.ErrMayNotCreate):
		m.Why = store.IssueNotAllowed
	case errors.Is(err, github.ErrIssuesOff):
		m.Why = store.IssuesOff
	case network.Failed(err):
		m.Why = store.IssueUnreached
	}
	return m
}

func failedFor(why, detail string) store.IssueMade {
	return store.IssueMade{State: store.IssueFailed, Why: why, Detail: detail}
}

// createIssue creates an issue the user approved, on GitHub or in Linear, and says how it went, with its address.
func (s *Strange) createIssue(ctx context.Context, it store.Item) (store.IssueMade, string) {
	if it.Repo != "" {
		return s.createOnGitHub(ctx, it)
	}
	if strings.TrimSpace(it.Team) == "" {
		return failedFor(store.IssueNoTeam, "it names no team, and its repository has none in kamar.yaml"), ""
	}
	key := s.linearKey()
	if key == "" {
		return failedFor(store.IssueNoLinear, "this kamar has no Linear key"), ""
	}
	i, missing, err := linear.Client{Key: key}.Create(ctx, it.Team, it.Title, it.Body, it.Labels)
	if err != nil {
		return notCreated(err), ""
	}
	return store.IssueMade{State: store.IssueCreated, Ref: i.Identifier, Missing: missing}, i.URL
}

// createOnGitHub creates an issue in the repository the user saw when they approved it.
func (s *Strange) createOnGitHub(ctx context.Context, it store.Item) (store.IssueMade, string) {
	if s.GitHub == nil {
		return failedFor(store.IssueNoGitHub, "this kamar has no access to GitHub"), ""
	}
	r, c, err := s.GitHub(ctx, it.Source)
	if err != nil {
		return failedFor(store.IssueNoGitHub, err.Error()), ""
	}
	if !strings.EqualFold(r.String(), it.Repo) {
		return failedFor(store.IssueMoved, fmt.Sprintf("the repository is now %s, not %s", r, it.Repo)), ""
	}
	i, missing, err := c.CreateIssue(ctx, r, it.Title, it.Body, it.Labels)
	if err != nil {
		return notCreated(err), ""
	}
	return store.IssueMade{State: store.IssueCreated, Ref: fmt.Sprintf("%s#%d", r, i.Number), Missing: missing}, i.URL
}
