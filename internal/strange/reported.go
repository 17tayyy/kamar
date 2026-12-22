package strange

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// Reported proposes, once a task that ends with its report is done, the issues of Linear its report proposes, on the
// task's one proposal, each an item the user approves or not in the Inbox: none is created before. An issue without a
// team goes to the team of the task's repository in kamar.yaml. When the task ran again, those of its earlier report
// that still wait leave, for the new ones or for none. The issue of a defect that waits already, that the user approved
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
	team := s.teamOf(t.Source)
	learned := s.learnedWaiting(t.ID)
	var items []store.Item
	said, gone := map[int]bool{}, map[string]bool{}
	for _, d := range r.Issues {
		it := store.Item{Kind: store.ItemIssue, Target: t.ID, Source: t.Source, Title: d.Title, Body: d.Body, Team: strings.ToUpper(d.Team), Labels: d.Labels, Reported: true}
		if it.Team == "" {
			it.Team = team
		}
		found := s.defectIn(it)
		if i := slices.IndexFunc(learned, func(l store.Item) bool { return s.defectIn(l).same(found) }); i >= 0 {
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
	if s.replaceOn(t, items, func(it store.Item) bool { return it.Reported || gone[itemKey(it)] }) == "" && len(items) > 0 {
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

// createIssue creates in Linear an issue the user approved, and says what came of it, with its address and, once
// created, its id.
func (s *Strange) createIssue(ctx context.Context, it store.Item) (said, url, id string) {
	if strings.TrimSpace(it.Team) == "" {
		return "not created: it names no team, and its repository has none in kamar.yaml", "", ""
	}
	if s.LinearKey == nil {
		return "not created: this kamar has no Linear key", "", ""
	}
	key, err := s.LinearKey()
	if err != nil || key == "" {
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
