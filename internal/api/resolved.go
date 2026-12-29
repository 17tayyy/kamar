package api

import (
	order "cmp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// How the user settled what waited for them.
const (
	resolvedMerged   = "merged"
	resolvedAnswered = "answered"
	resolvedChanges  = "changes"
	resolvedAgain    = "again"
	resolvedApproved = "approved"
	resolvedDropped  = "dropped"
)

// boardResolved is something that waited for the user and was settled today: a pull request a person merged,
// a task they had go on, the decisions of a pull request they settled, or a proposal they decided.
type boardResolved struct {
	Title    string    `json:"title"`
	Project  string    `json:"project,omitempty"`
	Task     string    `json:"task,omitempty"`
	Pull     string    `json:"pull,omitempty"`
	Proposal string    `json:"proposal,omitempty"`
	How      string    `json:"how"`
	At       time.Time `json:"at"`
}

// resolvedMost is how many of what the user settled today the board gives.
const resolvedMost = 30

// resolved is what the user settled since today started, the latest first. A work is there once, for the last of it.
func (b boardReads) resolved(today time.Time) ([]boardResolved, error) {
	all := []boardResolved{}
	add := func(r boardResolved, repo string) {
		if b.has(repo) && r.Title != "" {
			r.Project = b.projects[strings.ToLower(repo)]
			all = append(all, r)
		}
	}
	for _, p := range b.pulls {
		if p.Pull.Merged != nil && !p.Pull.Merged.Before(today) && !watch.MergedAloneBy(b.Store, p) {
			add(boardResolved{Title: p.Pull.Title, Task: p.TaskID, Pull: pullKeyOf(p.Repo, p.Pull.Number), How: resolvedMerged, At: *p.Pull.Merged}, p.Repo)
		}
	}
	replies, err := b.Store.RepliesSince(today)
	if err != nil {
		return nil, err
	}
	for _, r := range replies {
		t, ok := b.byID[r.Task]
		if !ok {
			if t, err = b.Store.Glance(r.Task); err != nil {
				continue
			}
		}
		how := resolvedAgain
		switch r.After {
		case store.Waiting:
			how = resolvedAnswered
		case store.Done:
			how = resolvedChanges
		}
		add(boardResolved{Title: firstLine(t.Text, 120), Task: t.ID, How: how, At: r.At}, b.Tools.RepoOf(b.ctx, t.Source))
	}
	answers, err := b.Store.PullAnswers("", 0)
	if err != nil {
		return nil, err
	}
	for key, of := range answers {
		p, ok := b.byKey[key]
		for _, a := range of {
			if ok && !a.ByKamar && !a.At.Before(today) {
				add(boardResolved{Title: p.Pull.Title, Task: p.TaskID, Pull: key, How: resolvedAnswered, At: a.At}, p.Repo)
			}
		}
	}
	proposals, err := b.Store.ProposalsDecidedSince(today)
	if err != nil {
		return nil, err
	}
	for _, p := range proposals {
		how := map[store.ProposalState]string{store.Approved: resolvedApproved, store.Rejected: resolvedDropped}[p.State]
		i := slices.IndexFunc(p.Items, func(it store.Item) bool { return it.Kind != store.ItemNote })
		if how == "" || i < 0 {
			continue
		}
		it := p.Items[i]
		repo := it.Repo
		if repo == "" && it.Source != "" {
			repo = b.Tools.RepoOf(b.ctx, it.Source)
		}
		add(boardResolved{Title: firstLine(order.Or(it.Title, it.Task, p.Why), 120), Proposal: p.ID, How: how, At: p.Decided}, repo)
	}
	slices.SortStableFunc(all, func(x, y boardResolved) int {
		return order.Or(y.At.Compare(x.At), order.Compare(x.Title, y.Title))
	})
	seen := map[string]bool{}
	out := slices.DeleteFunc(all, func(r boardResolved) bool {
		work := order.Or(r.Task, strings.ToLower(r.Pull), r.Proposal)
		was := seen[work]
		seen[work] = true
		return was
	})
	return out[:min(len(out), resolvedMost)], nil
}
