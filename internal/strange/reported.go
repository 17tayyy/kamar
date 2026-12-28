package strange

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/network"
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
	public := sync.OnceValue(func() bool { return s.readByAnyone(ctx, rp, t.Source) })
	learned := s.learnedWaiting(t.ID)
	var items []store.Item
	said, gone := map[int]bool{}, map[string]bool{}
	for _, d := range r.Issues {
		it := store.Item{Kind: store.ItemIssue, Target: t.ID, Source: t.Source, Title: d.Title, Body: d.Body, Labels: d.Labels, Reported: true}
		// A team the report names counts unless the user chose GitHub, or has no Linear.
		if onGitHub != "" && (d.Team == "" || rp.Issues == config.IssuesGitHub || s.linearKey() == "") {
			it.Repo, it.Public = onGitHub, public()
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
			n, said := s.noteOfMade(context.WithoutCancel(ctx), now.Items[i], made)
			if now, _, err = s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool {
				it.Made, it.URL, it.Outcome = &made, url, outcomeOf(made)+said
				return true
			}); err == nil && n.issue != "" {
				s.decidedIssues(now.Items, map[int]withNote{i: n})
				s.notesOfIssues(context.WithoutCancel(ctx), now, map[int]withNote{i: n}, nil)
				if n.path != "" {
					s.catchUp(now.Items[i].Target, n.path)
				}
			}
		}
		s.creating.Delete(at)
		if err != nil {
			return p, err
		}
		p = now
	}
	return p, nil
}

// noteOfMade writes the note that goes with an issue just created in Linear, kept until it closes, and says what came of
// it, to follow what came of the issue. One not created keeps its note, for when the user has it created again.
func (s *Strange) noteOfMade(ctx context.Context, it store.Item, made store.IssueMade) (withNote, string) {
	if made.State != store.IssueCreated || it.Repo != "" {
		return withNote{}, ""
	}
	if it.Note == "" {
		return withNote{issue: made.Ref}, ""
	}
	n, said := s.keepWithIssue(ctx, it, made.Ref)
	return n, "; " + said
}

// WaitAgain has the issues of an approved proposal that were not created wait again for CreateIssues: those numbered in
// items, counting from 1, or, with none, all but those whose answer was lost, which may be there and only the user has
// created again.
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
