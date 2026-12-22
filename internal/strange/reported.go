package strange

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// Reported proposes, once a task that ends with its report is done, the issues of Linear its report proposes, each an
// item the user approves or not in the Inbox: none is created before. An issue without a team goes to the team of the
// task's repository in kamar.yaml. When the task ran again, an earlier proposal of its issues that still waits is
// superseded, by the new one or, when the new report proposes none, by nothing.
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
	var items []store.Item
	for _, d := range r.Issues {
		it := store.Item{Kind: store.ItemIssue, Target: t.ID, Title: d.Title, Body: d.Body, Team: strings.ToUpper(d.Team), Labels: d.Labels}
		if it.Team == "" {
			it.Team = team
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
	why := fmt.Sprintf("Issues of Linear the report of task %s (%s) proposes.", t.ID, clip(firstLine(t.Text), 80))
	if s.speaksSpanish() {
		why = fmt.Sprintf("Issues de Linear que propone el informe del trabajo %s (%s).", t.ID, clip(firstLine(t.Text), 80))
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

// issuesWaiting are the pending proposals of the issues of a task's report, not the one of what it learned.
func (s *Strange) issuesWaiting(task string) []string {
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
