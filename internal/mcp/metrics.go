package mcp

import (
	"context"
	"encoding/json"
	"time"

	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/watch"
)

func init() {
	tools = append(tools, tool{
		Name:  "get_metrics",
		Title: "How far kamar's work goes without a person",
		Description: "How much kamar's work can be trusted, by week, the current one first, for all the repositories and " +
			"for each: of the tasks created that week and ended, the part that reached an approved change, with its pull " +
			"request when it wanted one, without a person stepping in (autonomous_rate, the main figure); the part " +
			"approved at the first round; the median of rounds and why each round was needed (task, gates, review, " +
			"minors, person, kamar, unfinished); the times a person stepped in: answering a question, telling it " +
			"something after it ended, having it go on after it was cut short or failed, and while it worked; how many " +
			"ended done, needs_human, failed, waiting or cancelled, and why; and the medians of the time queued, at " +
			"work and from ended to its pull request merged, in seconds; and how many pull requests kamar merged by itself, " +
			"with no person asking (merged_alone); how many notes the tasks learned kamar kept in the brain on its own, " +
			"once the reviewer of the notes approved them (notes_kept), and how many of those a later check of the brain " +
			"found out of date (notes_stale); and what the tasks cost: in all, by part, the median by task, the tasks " +
			"that ended done against those that ended needs_human or failed, and the costliest. Costs are " +
			"estimates at API prices (cost_note): with a subscription plan nobody pays them, they serve to compare. With " +
			"tasks, each task's own figures. With agents, what each of the agents a task goes through did in the current " +
			"week (planner, agent of the task, its trial end to end, reviewer, what it learned, reviewer of the notes): " +
			"what it cost, which adds up to the week's cost_usd, its runs, what it counts and its latest results.",
		InputSchema: object(nil, map[string]any{
			"project": str(projArg),
			"repo":    str(repoArg),
			"weeks":   integer("How many weeks, the current one and those before it. Default 4, at most 52."),
			"tasks":   boolean("Also each task's own figures."),
			"agents":  boolean("Also what each agent did in the current week."),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         getMetrics,
	})
}

func getMetrics(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		Weeks  int    `json:"weeks"`
		Tasks  bool   `json:"tasks"`
		Agents bool   `json:"agents"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	switch {
	case a.Weeks <= 0:
		a.Weeks = 4
	case a.Weeks > 52:
		a.Weeks = 52
	}
	now := s.clock()
	since := metrics.WeekOf(now, time.Local).AddDate(0, 0, -7*(a.Weeks-1))
	tasks, err := s.Store.List(50000)
	if err != nil {
		return nil, err
	}
	replies, err := s.Store.Replies()
	if err != nil {
		return nil, err
	}
	said, err := s.Store.MessageCounts()
	if err != nil {
		return nil, err
	}
	byTask, byURL, err := s.Store.Merges()
	if err != nil {
		return nil, err
	}
	alone, err := s.Store.FlagsWith(watch.MergedAlone)
	if err != nil {
		return nil, err
	}
	learned, err := s.Store.Learned()
	if err != nil {
		return nil, err
	}
	var ins []metrics.Input
	for _, t := range tasks {
		if t.Created.Before(since) {
			break
		}
		name := s.repoOf(ctx, t.Source)
		if (a.Repo != "" && !refers(a.Repo, t.Source, name)) || !s.inScope(ctx, t.Source, name) {
			continue
		}
		merged, ok := byTask[t.ID]
		if !ok && t.PRURL != "" {
			merged = byURL[t.PRURL]
		}
		ins = append(ins, metrics.Input{Task: t, Repo: name, Replies: replies[t.ID], Messages: said[t.ID], Merged: merged,
			MergedAlone: alone[t.ID] != "", Learned: learned[t.ID]})
	}
	rep := metrics.Weekly(ins, now, a.Weeks, time.Local)
	if a.Repo == "" && s.Project == "" {
		reads, err := s.Store.UsageReads(since)
		if err != nil {
			return nil, err
		}
		metrics.AddUsageReads(&rep, reads, time.Local)
	}
	if a.Agents {
		rep.Agents = metrics.AgentsOf(ins, rep.Weeks[0], time.Local)
	}
	if !a.Tasks {
		rep.Tasks = nil
	}
	return rep, nil
}
