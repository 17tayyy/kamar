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
			_ = s.Store.Decide(e, store.Superseded)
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

// createIssue creates an issue the user approved, on GitHub or in Linear, and says what came of it, with its address.
func (s *Strange) createIssue(ctx context.Context, it store.Item) (string, string) {
	if it.Repo != "" {
		return s.createOnGitHub(ctx, it)
	}
	if strings.TrimSpace(it.Team) == "" {
		return "not created: it names no team, and its repository has none in kamar.yaml", ""
	}
	key := s.linearKey()
	if key == "" {
		return "not created: this kamar has no Linear key", ""
	}
	i, missing, err := linear.Client{Key: key}.Create(ctx, it.Team, it.Title, it.Body, it.Labels)
	if err != nil {
		return "not created: " + err.Error(), ""
	}
	out := "created " + i.Identifier
	if len(missing) > 0 {
		out += ", without the labels Linear does not have: " + strings.Join(missing, ", ")
	}
	return out, i.URL
}

// createOnGitHub creates an issue in the repository the user saw when they approved it.
func (s *Strange) createOnGitHub(ctx context.Context, it store.Item) (string, string) {
	if s.GitHub == nil {
		return "not created: this kamar has no access to GitHub", ""
	}
	r, c, err := s.GitHub(ctx, it.Source)
	if err != nil {
		return "not created: " + err.Error(), ""
	}
	if !strings.EqualFold(r.String(), it.Repo) {
		return fmt.Sprintf("not created: the repository is now %s, not %s", r, it.Repo), ""
	}
	i, missing, err := c.CreateIssue(ctx, r, it.Title, it.Body, it.Labels)
	if err != nil {
		return "not created: " + err.Error(), ""
	}
	out := fmt.Sprintf("created %s#%d", r, i.Number)
	if len(missing) > 0 {
		out += ", without the labels GitHub does not have or let kamar set: " + strings.Join(missing, ", ")
	}
	return out, i.URL
}
