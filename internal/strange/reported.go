package strange

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/store"
)

// Reported proposes, on the task's one proposal, the issues of its report in place of those of its earlier one. It leaves
// out that of a defect that waits, or that the user approved and is open: approving both would create it twice. Nor does it
// propose one they left uncreated.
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
		} else {
			it.Team = cmp.Or(strings.ToUpper(d.Team), rp.LinearTeam())
			it.TeamNamed = !strings.EqualFold(it.Team, rp.LinearTeam())
		}
		found := s.defectIn(it)
		if i := slices.IndexFunc(learned, func(l store.Item) bool { return it.Repo == "" && s.defectIn(l).same(found) }); i >= 0 {
			if both := inWordsOf(learned[i], it); !said[i] && !sameWords(both, learned[i]) {
				items, gone[itemKey(learned[i])] = append(items, both), true
			}
			said[i] = true
			continue
		}
		left := s.decidedOn(t.Source, found, func(o defect) bool { return o.Left })
		if left || s.issueWaiting(t, found, false) != "" || s.issueOpen(t.Source, found) || s.learnedIssue(t.ID, found) {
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
		if p.Task == "" && slices.ContainsFunc(p.Items, func(it store.Item) bool {
			return it.Kind == store.ItemIssue && it.Target == task && it.Note == ""
		}) {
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
		var was store.IssueMade
		now, took, err := s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool {
			if it.Made == nil || it.Made.State != store.IssueWaits {
				return false
			}
			was = *it.Made
			it.Made = &store.IssueMade{State: store.IssueCreating}
			return true
		})
		if err == nil && took {
			made, url := s.createOrFind(context.WithoutCancel(ctx), now, i, was)
			now, err = s.keepMade(context.WithoutCancel(ctx), now, i, made, url)
		}
		s.creating.Delete(at)
		if err != nil {
			return p, err
		}
		p = now
	}
	return p, nil
}

// createOrFind creates the issue of an item of a decided proposal, unless Linear has it: from a time its answer was lost,
// or made by hand once kamar could not. It looks for it when was, how it stood, says it is tried again, and when its answer
// is lost now.
func (s *Strange) createOrFind(ctx context.Context, p store.Proposal, i int, was store.IssueMade) (store.IssueMade, string) {
	if was.Again || was.Maybe {
		made, url, err := s.inLinear(ctx, p, i)
		if err != nil {
			made = notCreated(err)
			if was.Maybe {
				made.State = store.IssueUnsure
			}
			return made, ""
		}
		if made.Ref != "" {
			return made, url
		}
	}
	made, url := s.createIssue(ctx, p.Items[i])
	if made.State == store.IssueUnsure {
		if found, at, err := s.inLinear(ctx, p, i); err == nil && found.Ref != "" {
			return found, at
		}
	}
	return made, url
}

// clocksApart is how far apart the clocks of kamar and Linear may be.
const clocksApart = 5 * time.Minute

// inLinear is the issue of an item of a decided proposal as Linear has it, by its team and title and created since the user
// decided, or one with no Ref when it is not there. It does not look on GitHub, nor for one with no team.
func (s *Strange) inLinear(ctx context.Context, p store.Proposal, i int) (store.IssueMade, string, error) {
	it := p.Items[i]
	if it.Repo != "" || strings.TrimSpace(it.Team) == "" {
		return store.IssueMade{}, "", nil
	}
	key := s.linearKey()
	if key == "" {
		return store.IssueMade{}, "", errNoLinearKey
	}
	found, err := linear.Client{Key: key}.Titled(ctx, it.Team, it.Title, p.Decided.Add(-clocksApart))
	if err != nil {
		return store.IssueMade{}, "", err
	}
	for _, f := range found {
		if !slices.ContainsFunc(p.Items, func(o store.Item) bool { return o.Made != nil && o.Made.Ref == f.Identifier }) {
			return store.IssueMade{State: store.IssueCreated, Ref: f.Identifier}, f.URL, nil
		}
	}
	return store.IssueMade{}, "", nil
}

// keepMade keeps how creating the issue of an item went, with its note, which waited for it.
func (s *Strange) keepMade(ctx context.Context, p store.Proposal, i int, made store.IssueMade, url string) (store.Proposal, error) {
	n, said := s.noteOfMade(ctx, p.Items[i], made)
	p, _, err := s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool {
		it.Made, it.URL, it.Outcome = &made, url, outcomeOf(made)+said
		return true
	})
	if err != nil || n.issue == "" {
		return p, err
	}
	s.decidedIssues(p.Items, map[int]withNote{i: n})
	s.notesOfIssues(ctx, p, map[int]withNote{i: n}, nil)
	if n.path != "" {
		s.catchUp(p.Items[i].Target, n.path)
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
// tried again. One with no team, or with one Linear does not have, takes the one Settings have by now for its
// repository, unless its report named it: the user approved creating it in that one.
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
			if why := it.Made.Why; !it.TeamNamed && (why == store.IssueNoTeam || why == store.IssueNoSuchTeam) {
				it.Team = cmp.Or(s.teamOf(it.Source), it.Team)
			}
			it.Made, it.Outcome = &store.IssueMade{State: store.IssueWaits, Again: true, Maybe: it.Made.State == store.IssueUnsure}, ""
			return true
		}); err != nil {
			return p, err
		}
	}
	return p, nil
}

// LeaveIssues takes off what waits for the user a proposal they approved, and leaves uncreated the issues that are missing,
// which count as turned down: they are not proposed again, and their notes go to the reviewer of the notes.
func (s *Strange) LeaveIssues(ctx context.Context, id string) (store.Proposal, error) {
	p, err := s.Store.GetProposal(id)
	if err != nil {
		return p, err
	}
	p, left, err := s.Store.LeaveIssues(p.ID)
	if err != nil {
		return p, err
	}
	// What the user decided of the others was settled as they did.
	down := p
	down.Items = slices.Clone(p.Items)
	for i := range down.Items {
		down.Items[i].Kept = !slices.Contains(left, i)
	}
	s.decidedIssues(down.Items, nil)
	s.notesOfIssues(context.WithoutCancel(ctx), down, nil, nil)
	return p, nil
}

// ResumeIssues goes on with the issues a kamar that stopped halfway left: it creates those it had not asked for yet, and
// leaves for the user the one it was creating, which may be there, unless it finds it in Linear.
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
			// Whoever had it keeps how it went before it lets it go, so this reads it after.
			if p, err = s.Store.GetProposal(p.ID); err != nil {
				return err
			}
			if m := p.Items[i].Made; m == nil || m.State != store.IssueCreating {
				continue
			}
			made, url, err := s.inLinear(ctx, p, i)
			if err != nil || made.Ref == "" {
				made = store.IssueMade{State: store.IssueUnsure}
			}
			if p, err = s.keepMade(ctx, p, i, made, url); err != nil {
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
	case m.State == store.IssueUnsure && m.Why != "":
		return "maybe created: kamar could not look for it in Linear: " + m.Detail
	case m.State == store.IssueUnsure:
		return "maybe created: the answer was lost: " + m.Detail
	}
	return "not created: " + m.Detail
}

var errNoLinearKey = errors.New("this kamar has no Linear key")

// notCreated is why an issue was not created, as err says it.
func notCreated(err error) store.IssueMade {
	m := store.IssueMade{State: store.IssueFailed, Why: store.IssueRefused, Detail: err.Error()}
	switch {
	case errors.Is(err, errNoLinearKey):
		m.Why = store.IssueNoLinear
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
		return notCreated(errNoLinearKey), ""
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
