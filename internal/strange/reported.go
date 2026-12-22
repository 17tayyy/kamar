package strange

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// Reported proposes, once a task that ends with its report is done, the issues its report proposes, on the task's one
// proposal, each an item the user approves or not in the Inbox: none is created before. An issue goes where those of the
// task's repository come from, its team in Linear or the repository itself on GitHub, unless it names another team of
// Linear. When the task ran again, those of its earlier report that still wait leave, for the new ones or for none. The issue of a defect that waits already, that the user approved
// and is still open, or that the task proposed with what it learned, is left out: approving both would create it twice.
// That of what the task learned, while it waits, takes the words of the report.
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
	rp := s.repoAt(t.Source)
	onGitHub := ""
	if gr, err := github.Upstream(ctx, t.Source); err == nil && rp.IssuesFrom() == config.IssuesGitHub {
		onGitHub = gr.String()
	}
	learned := s.learnedWaiting(t.ID)
	var items []store.Item
	said, gone := map[int]bool{}, map[string]bool{}
	for _, d := range r.Issues {
		it := store.Item{Kind: store.ItemIssue, Target: t.ID, Source: t.Source, Title: d.Title, Body: d.Body, Labels: d.Labels, Reported: true}
		// A team the report names counts unless the user chose GitHub, or has no Linear.
		if onGitHub != "" && (d.Team == "" || rp.Issues == config.IssuesGitHub || s.linearKey() == "") {
			it.Repo = onGitHub
		} else if it.Team = strings.ToUpper(d.Team); it.Team == "" {
			it.Team = rp.LinearTeam()
		}
		found := s.defectIn(it)
		if i := slices.IndexFunc(learned, func(l store.Item) bool { return it.Repo == "" && s.defectIn(l).same(found) }); i >= 0 {
			if both := inWordsOf(learned[i], it); !said[i] && !sameWords(both, learned[i]) {
				items, gone[itemKey(learned[i])] = append(items, both), true
			}
			said[i] = true
			continue
		}
		if s.issueWaiting(t, found, false) != "" || s.issueOpen(t.Source, found) || s.learnedIssue(t.ID, found) {
			continue
		}
		items = append(items, it)
	}
	if s.replaceOn(ctx, t, items, func(it store.Item) bool { return it.Reported || gone[itemKey(it)] }) == "" && len(items) > 0 {
		return
	}
	for _, e := range s.reportsApart(t.ID) {
		if err := s.Store.Decide(e, store.Superseded); err != nil {
			log.Printf("superseding the issues of the report of task %s before: %v", t.ID, err)
		}
	}
}

// sameWords says whether two issues say the same, for the same team.
func sameWords(a, b store.Item) bool {
	return a.Title == b.Title && a.Body == b.Body && a.Team == b.Team && slices.Equal(a.Labels, b.Labels)
}

// learnedWaiting are the issues that wait of the defects a task learned of.
func (s *Strange) learnedWaiting(task string) []store.Item {
	ps, err := s.Store.PendingOf(task)
	if err != nil {
		return nil
	}
	var out []store.Item
	for _, p := range ps {
		for _, it := range p.Items {
			if it.Kind == store.ItemIssue && !it.Reported {
				out = append(out, it)
			}
		}
	}
	return out
}

// learnedIssue says whether a task proposed the issue of a defect with what it learned, whatever the user decided.
func (s *Strange) learnedIssue(task string, d defect) bool {
	ps, err := s.Store.Proposals("", false, 1000)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(ps, func(p store.Proposal) bool {
		return p.Task == task && slices.ContainsFunc(p.Items, func(it store.Item) bool {
			return it.Kind == store.ItemIssue && !it.Reported && s.defectIn(it).same(d)
		})
	})
}

// reportsApart are the pending proposals of the issues of a task's report from before they went on its one proposal.
func (s *Strange) reportsApart(task string) []string {
	ps, err := s.Store.Proposals("", true, 1000)
	if err != nil {
		return nil
	}
	var ids []string
	for _, p := range ps {
		if p.Task == "" && slices.ContainsFunc(p.Items, func(it store.Item) bool { return it.Kind == store.ItemIssue && it.Target == task && it.Note == "" }) {
			ids = append(ids, p.ID)
		}
	}
	return ids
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

// createIssue creates an issue the user approved, on GitHub or in Linear, and says what came of it, with its address and,
// once created in Linear, its id there.
func (s *Strange) createIssue(ctx context.Context, it store.Item) (said, url, id string) {
	if it.Repo != "" {
		said, url = s.createOnGitHub(ctx, it)
		return said, url, ""
	}
	if strings.TrimSpace(it.Team) == "" {
		return "not created: it names no team, and its repository has none in kamar.yaml", "", ""
	}
	key := s.linearKey()
	if key == "" {
		return "not created: this kamar has no Linear key", "", ""
	}
	i, missing, err := linear.Client{Key: key}.Create(ctx, it.Team, it.Title, it.Body, it.Labels)
	if err != nil {
		return "not created: " + err.Error(), "", ""
	}
	out := "created " + i.Identifier
	if len(missing) > 0 {
		out += ", without the labels Linear does not have: " + strings.Join(missing, ", ")
	}
	return out, i.URL, i.Identifier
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
