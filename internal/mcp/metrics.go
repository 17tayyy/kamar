package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/17tayyy/wong/memory/noteuse"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/store"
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
			"with no person asking (merged_alone); in after_merge, of the pull requests whose 14 and whose 30 days " +
			"after the merge ended that week, whenever their tasks were created (pulls), how many got in those days fixes that " +
			"changed lines they wrote (fixed, its part fixed_rate, and fixes in all) and how many were reverted, by what the " +
			"title of each later commit says; how many notes the tasks learned kamar kept in the brain on its own, " +
			"once the reviewer of the notes approved them (notes_kept), and how many of those a later check of the brain " +
			"found out of date (notes_stale); and what the tasks cost: in all, by part, the median by task, the tasks " +
			"that ended done against those that ended needs_human or failed, and the costliest. Costs are " +
			"estimates at API prices (cost_note): with a subscription plan nobody pays them, they serve to compare. With " +
			"tasks, each task's own figures. With agents, what each of the agents a task goes through did in the current " +
			"week (planner, agent of the task, its trial end to end, reviewer, what it learned, reviewer of the notes): " +
			"what it cost, which adds up to the week's cost_usd, its runs, what it counts and its latest results. With " +
			"configs, what each agent did over the weeks with each model and effort it ran with (configuration): its runs, " +
			"what they cost, their tokens apart in input, output, cache_write and cache_read, what its runs said (verdicts), " +
			"and of the tasks it ran in, how many ended, were approved at the first round (first_pass) and their rounds. With " +
			"brain, whether the notes of the user's brain serve, by shelf: the notes most tasks of the weeks received " +
			"(in the block their prompt began with or from the hook on files), those no task received in the last " +
			"unused_weeks weeks, but the newer ones and those only for the user's sessions, the findings of the reviewer that repeat a note their task had received (a sign the note " +
			"does not do and a rule should), and of the notes the user's sessions read, how each had reached the session: " +
			"the hook of the user's messages (prompt), the hook on files (file), a search (search), the shelf's index " +
			"(index) or none of these (other). And each note's utility, what tasks and sessions did with it, the older the " +
			"less (half every half_life_weeks): the notes that serve best (serving), those a task said confused it lately " +
			"(confusing, with why), and those given to ignored_after tasks or more that helped none of them, though a session may have read them (ignored). " +
			"It archives nothing: it is for deciding.",
		InputSchema: object(nil, map[string]any{
			"project": str(projArg),
			"repo":    str(repoArg),
			"weeks":   integer("How many weeks, the current one and those before it. Default 4, at most 52."),
			"tasks":   boolean("Also each task's own figures."),
			"agents":  boolean("Also what each agent did in the current week."),
			"configs": boolean("Also what each agent did over the weeks with each model and effort."),
			"brain":   boolean("Also how the notes of the brain served, by shelf."),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         getMetrics,
	})
}

func getMetrics(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo    string `json:"repo"`
		Weeks   int    `json:"weeks"`
		Tasks   bool   `json:"tasks"`
		Agents  bool   `json:"agents"`
		Configs bool   `json:"configs"`
		Brain   bool   `json:"brain"`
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
	use := s.Config.Get().NoteUse
	from := since
	if unused := now.AddDate(0, 0, -7*use.Weeks()); a.Brain && unused.Before(from) {
		from = unused
	}
	ins, err := s.measured(ctx, from, a.Repo)
	if err != nil {
		return nil, err
	}
	merges, err := s.merges(ctx, since, a.Repo)
	if err != nil {
		return nil, err
	}
	rep := metrics.Weekly(ins, now, a.Weeks, time.Local)
	metrics.AddAfterMerge(&rep, merges, time.Local)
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
	if a.Configs {
		rep.Configs = metrics.ConfigsOf(ins, rep.Weeks, time.Local)
	}
	if a.Brain {
		if rep.Brain, err = s.brainUse(ctx, ins, a.Repo, since, now, use); err != nil {
			return nil, err
		}
	}
	if !a.Tasks {
		rep.Tasks = nil
	}
	return rep, nil
}

// measured are the tasks created from from on, of repo when it names one, with what the metrics read of each: it keeps no
// whole report, for many who ask at once not to hold every one of them each.
func (s *Server) measured(ctx context.Context, from time.Time, repo string) ([]metrics.Input, error) {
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
	after, err := s.Store.AfterMerges()
	if err != nil {
		return nil, err
	}
	var ins []metrics.Input
	err = s.Store.EachSince(from, func(t store.Task) error {
		name := s.repoOf(ctx, t.Source)
		if (repo != "" && !refers(repo, t.Source, name)) || !s.inScope(ctx, t.Source, name) {
			return nil
		}
		merged, ok := byTask[t.ID]
		if !ok && t.PRURL != "" {
			merged = byURL[t.PRURL]
		}
		t.Report = metrics.Lean(t.Report)
		ins = append(ins, metrics.Input{Task: t, Repo: name, Replies: replies[t.ID], Messages: said[t.ID], Merged: merged,
			MergedAlone: alone[t.ID] != "", Learned: learned[t.ID], After: after[t.ID]})
		return nil
	})
	return ins, err
}

// merges are the pull requests of tasks, whenever those were created, whose days after their merge ended from since on,
// with what mended each, of repo when it names one.
func (s *Server) merges(ctx context.Context, since time.Time, repo string) ([]metrics.Merge, error) {
	after, err := s.Store.AfterMerges()
	if err != nil {
		return nil, err
	}
	byTask, _, err := s.Store.Merges()
	if err != nil {
		return nil, err
	}
	var out []metrics.Merge
	for id, a := range after {
		merged, ok := byTask[id]
		if !ok || len(a) == 0 || merged.AddDate(0, 0, a[len(a)-1].Days).Before(since) {
			continue
		}
		t, err := s.Store.Glance(id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if name := s.repoOf(ctx, t.Source); (repo == "" || refers(repo, t.Source, name)) && s.inScope(ctx, t.Source, name) {
			out = append(out, metrics.Merge{Repo: name, At: merged, After: a})
		}
	}
	return out, nil
}

// brainUse is how the notes of the brain served the tasks of ins and the user's sessions: of every shelf, or, for a
// repository or a project, of the shelves of their projects and those the tasks received notes from.
func (s *Server) brainUse(ctx context.Context, ins []metrics.Input, repo string, since, now time.Time, use config.NoteUse) ([]metrics.ShelfUse, error) {
	files, err := s.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	reads, err := s.Store.NoteReads(since)
	if err != nil {
		return nil, err
	}
	var shelves []string
	if repo != "" || s.Project != "" {
		var names []string
		for _, in := range ins {
			names = append(names, in.Repo)
		}
		if repo == "" {
			for _, r := range s.repos() {
				names = append(names, s.repoOf(ctx, r.Source))
			}
		}
		shelves = append([]string{"me"}, memory.Brain{Store: s.Store}.ShelvesOf(names)...)
		for _, in := range ins {
			for _, p := range metrics.Measure(in, time.Local).Received {
				if shelf, _ := memory.ShelfOf(p); shelf != "" && !slices.Contains(shelves, shelf) {
					shelves = append(shelves, shelf)
				}
			}
		}
	}
	versions, err := memory.Brain{Store: s.Store}.NoteVersions(0)
	if err != nil {
		return nil, err
	}
	lives := memory.LivesOf(versions)
	utility, marks, err := s.served(lives, use, now)
	if err != nil {
		return nil, err
	}
	lately, err := metrics.Lately(s.Store, lives, metrics.UnusedSince(now, use.Weeks()), now)
	if err != nil {
		return nil, err
	}
	return metrics.BrainUse(ins, metrics.BrainIn{Files: files, Reads: reads, Shelves: shelves, Since: since, Now: now, Lives: lives, Lately: lately,
		UnusedWeeks: use.Weeks(), RepeatScore: use.Score(), Utility: utility, Marks: marks, IgnoredAfter: use.Ignored()}), nil
}

// served is the utility of the notes that are in the brain and the marks the tasks left on them, those left where a note
// was before counting for where it is now.
func (s *Server) served(lives *memory.Lives, use config.NoteUse, now time.Time) (map[string]*noteuse.Utility, map[string][]store.NoteMark, error) {
	if err := notemarks.Refresh(s.Store, use.Score()); err != nil {
		return nil, nil, err
	}
	marks, err := s.Store.NoteMarks(time.Time{})
	if err != nil {
		return nil, nil, err
	}
	reads, err := s.Store.NoteReads(noteuse.Since(now, use.HalfLife()))
	if err != nil {
		return nil, nil, err
	}
	of := map[string][]store.NoteMark{}
	for i, m := range marks {
		if life := lives.At(m.Path, m.At); life != nil && !life.Gone {
			marks[i].Path = life.Path
			of[life.Path] = append(of[life.Path], marks[i])
		}
	}
	for i, r := range reads {
		if life := lives.At(r.Path, r.At); life != nil && !life.Gone {
			reads[i].Path = life.Path
		}
	}
	return notemarks.Of(marks, reads, now, use.HalfLife()), of, nil
}
