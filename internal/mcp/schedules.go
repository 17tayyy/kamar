package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

const scheduleArg = "The scheduled task: its id, the start of it, or its name."

var scheduleProps = map[string]any{
	"name": str("A short name for it, such as Weekly review."),
	"repo": str(repoArg + " It must be one of kamar's repositories."),
	"task": str("What each task it makes asks, written as for add_task."),
	"when": enum("How often it comes due: each week on some days at a time, each month on a day at a time, or every so many hours or days.",
		config.WhenWeek, config.WhenMonth, config.WhenEvery),
	"days":  list("With week, the days: " + strings.Join(config.Weekdays, ", ") + "."),
	"day":   integer("With month, the day of the month, from 1 to 31; past a month's last day, it comes due on its last."),
	"at":    str("With week or month, the time of day, as 09:00, in the time zone of kamar's settings."),
	"every": str("With every, how often: hours or days, such as 6h or 2d."),
	"start": enum("How each task it makes starts: auto, as an automatic task of the backlog does once the factory works alone, "+
		"there is room and the plan allows it; or ask, which leaves it in the backlog and waits for the user on the board, to start it or not.", "auto", "ask"),
	"machine": str("Where its tasks run: \"server\" for kamar's server, the name of one of the user's computers, or \"any\" for the first of them that can take each; empty for the one kamar's settings give."),
	"report": boolean("Whether each task it makes ends with its agent's report instead of a change: it only reads the repository, runs no gates " +
		"and opens no pull request, and the issues its report proposes, in Linear or on GitHub, wait for the user's approval on the board. Default false."),
	"on": boolean("Whether it runs when it comes due. Default true."),
}

func init() {
	edit := map[string]any{"id": str(scheduleArg)}
	for k, v := range scheduleProps {
		edit[k] = v
	}
	tools = append(tools,
		tool{
			Name:  "list_schedules",
			Title: "List the scheduled tasks",
			Description: "The scheduled tasks: work kamar makes a task of on its own each time it comes due, as a review each " +
				"Monday or an update of dependencies each month. Each with when it comes due and when next, how its tasks start, " +
				"whether it is on, and its last run: the task it made and how that ended, or why it made none.",
			InputSchema: object(nil, map[string]any{}),
			Annotations: readOnly,
			run:         listSchedules,
		},
		tool{
			Name:        "get_schedule",
			Title:       "Read a scheduled task",
			Description: "A scheduled task whole, with its history: each time it ran, the task it made and how that ended, or why it made none, as when its task before had not ended.",
			InputSchema: object([]string{"id"}, map[string]any{"id": str(scheduleArg)}),
			Annotations: readOnly,
			run:         getSchedule,
		},
		tool{
			Name:  "add_schedule",
			Title: "Schedule a task",
			Description: "Have kamar make a task on its own each time it comes due, first in the backlog: each week on some days " +
				"at a time, each month on a day at a time, or every so many hours or days. While the task it made last has not " +
				"ended, it makes none and says so in its history; after kamar's server was off, it runs once. Only when the user asks.",
			InputSchema: object([]string{"name", "repo", "task", "when"}, scheduleProps),
			Annotations: writes,
			run:         addSchedule,
		},
		tool{
			Name:        "edit_schedule",
			Title:       "Change a scheduled task",
			Description: "Change what a scheduled task says: only what is given changes. Only when the user asks.",
			InputSchema: object([]string{"id"}, edit),
			Annotations: idempotent,
			run:         editSchedule,
		},
		tool{
			Name:        "switch_schedule",
			Title:       "Turn a scheduled task on or off",
			Description: "Turn a scheduled task on, from its next time on, or off, so that it does not run. Only when the user asks.",
			InputSchema: object([]string{"id", "on"}, map[string]any{"id": str(scheduleArg), "on": boolean("On or off.")}),
			Annotations: idempotent,
			run:         switchSchedule,
		},
		tool{
			Name:  "run_schedule",
			Title: "Run a scheduled task now",
			Description: "Run a scheduled task now, whether on or off, without changing when it comes due next: it makes its task, " +
				"unless the task it made last has not ended. Only when the user asks.",
			InputSchema: object([]string{"id"}, map[string]any{"id": str(scheduleArg)}),
			Annotations: writes,
			run:         runSchedule,
		},
		tool{
			Name:        "delete_schedule",
			Title:       "Remove a scheduled task",
			Description: "Remove a scheduled task and its history; the tasks it made stay. Only when the user asks.",
			InputSchema: object([]string{"id"}, map[string]any{"id": str(scheduleArg)}),
			Annotations: stops,
			run:         deleteSchedule,
		},
	)
}

// scheduleView is a scheduled task as the user reads it: Machine as they gave it, empty for the settings' computer.
type scheduleView struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Repo     string      `json:"repo"`
	Task     string      `json:"task"`
	When     config.When `json:"when"`
	WhenText string      `json:"when_text"`
	Zone     string      `json:"zone"`
	Start    string      `json:"start"`
	Machine  string      `json:"machine"`
	Report   bool        `json:"report"`
	On       bool        `json:"on"`
	Next     *time.Time  `json:"next,omitempty"`
	Last     *runView    `json:"last,omitempty"`
	Runs     []runView   `json:"runs,omitempty"`
	Created  time.Time   `json:"created"`
}

// runView is one run of a scheduled task: the task it made and where that stands, or why it made none.
type runView struct {
	At    time.Time `json:"at"`
	By    string    `json:"by"`
	Task  string    `json:"task,omitempty"`
	State string    `json:"state,omitempty"`
	// Start is how its task starts, while it is in the backlog: ask when it waits for the user's OK.
	Start   string `json:"start,omitempty"`
	PR      string `json:"pr,omitempty"`
	PRState string `json:"pr_state,omitempty"`
	Skipped string `json:"skipped,omitempty"`
}

func (s *Server) runView(r store.ScheduleRun) runView {
	v := runView{At: r.At, By: r.By, Task: r.Task, Skipped: r.Skipped}
	if r.Task != "" {
		if t, err := s.Store.Glance(r.Task); err == nil {
			v.State, v.PR, v.PRState = string(t.State), t.PRURL, s.prState(t)
			if t.State == store.Backlog {
				v.Start = string(t.Start)
			}
		} else {
			v.State = "removed"
		}
	}
	return v
}

func (s *Server) scheduleView(ctx context.Context, sc store.Schedule, runs int) (scheduleView, error) {
	cfg := s.Config.Get()
	v := scheduleView{ID: sc.ID, Name: sc.Name, Repo: s.repoOf(ctx, sc.Source), Task: sc.Text, When: sc.When, WhenText: sc.When.String(),
		Zone: cfg.Location().String(), Start: string(sc.Start), Machine: sc.Machine, Report: sc.Report, On: sc.On, Created: sc.Created}
	if sc.On {
		v.Next = at(sc.Next)
	}
	list, err := s.Store.ScheduleRuns(sc.ID, max(runs, 1))
	if err != nil {
		return v, err
	}
	if len(list) > 0 {
		last := s.runView(list[0])
		v.Last = &last
	}
	if runs > 1 {
		v.Runs = []runView{}
		for _, r := range list {
			v.Runs = append(v.Runs, s.runView(r))
		}
	}
	return v, nil
}

func (s *Server) schedule(ctx context.Context, ref string) (store.Schedule, error) {
	sc, err := s.Store.GetSchedule(ref)
	if err != nil {
		return sc, err
	}
	if !s.inScope(ctx, sc.Source, "") {
		return sc, fmt.Errorf("%w: %s", store.ErrNoSchedule, ref)
	}
	return sc, nil
}

func listSchedules(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	all, err := s.Store.Schedules()
	if err != nil {
		return nil, err
	}
	out := []scheduleView{}
	for _, sc := range all {
		if !s.inScope(ctx, sc.Source, "") {
			continue
		}
		v, err := s.scheduleView(ctx, sc, 1)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func getSchedule(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	sc, err := s.schedule(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	return s.scheduleView(ctx, sc, 30)
}

type scheduleArgs struct {
	ID      string    `json:"id"`
	Name    *string   `json:"name"`
	Repo    *string   `json:"repo"`
	Task    *string   `json:"task"`
	When    *string   `json:"when"`
	Days    *[]string `json:"days"`
	Day     *int      `json:"day"`
	At      *string   `json:"at"`
	Every   *string   `json:"every"`
	Start   *string   `json:"start"`
	Machine *string   `json:"machine"`
	Report  *bool     `json:"report"`
	On      *bool     `json:"on"`
}

// apply puts what a says on sc, and reports whether when it comes due changed.
func (s *Server) apply(ctx context.Context, sc *store.Schedule, a scheduleArgs) (bool, error) {
	if a.Name != nil {
		sc.Name = *a.Name
	}
	if a.Task != nil {
		sc.Text = *a.Task
	}
	if a.Repo != nil {
		r, err := s.configured(ctx, *a.Repo)
		if err != nil {
			return false, err
		}
		sc.Source = r.Source
	}
	if a.Start != nil {
		start, err := store.ParseScheduleStart(*a.Start)
		if err != nil {
			return false, err
		}
		sc.Start = start
	}
	if a.Machine != nil {
		m := strings.TrimSpace(*a.Machine)
		if m != "" && !strings.EqualFold(m, "server") {
			name, err := s.Machine(m)
			if err != nil {
				return false, err
			}
			m = name
		} else if m != "" {
			m = "server"
		}
		sc.Machine = m
	}
	if a.Report != nil {
		sc.Report = *a.Report
	}
	if a.On != nil {
		sc.On = *a.On
	}
	w := sc.When
	if a.When != nil {
		w.Kind = strings.ToLower(strings.TrimSpace(*a.When))
	}
	if a.Days != nil {
		w.Days = nil
		for _, d := range *a.Days {
			w.Days = append(w.Days, strings.ToLower(strings.TrimSpace(d)))
		}
	}
	if a.Day != nil {
		w.Day = *a.Day
	}
	if a.At != nil {
		w.At = strings.TrimSpace(*a.At)
	}
	if a.Every != nil {
		w.Every = strings.ToLower(strings.TrimSpace(*a.Every))
	}
	switch w.Kind {
	case config.WhenWeek:
		w.Day, w.Every = 0, ""
		slices.SortFunc(w.Days, func(x, y string) int { return slices.Index(config.Weekdays, x) - slices.Index(config.Weekdays, y) })
		w.Days = slices.Compact(w.Days)
	case config.WhenMonth:
		w.Days, w.Every = nil, ""
	case config.WhenEvery:
		w.Days, w.Day, w.At = nil, 0, ""
	}
	changed := !slices.Equal(w.Days, sc.When.Days) || w.Kind != sc.When.Kind || w.Day != sc.When.Day || w.At != sc.When.At || w.Every != sc.When.Every
	sc.When = w
	return changed, nil
}

// next sets when sc comes due next, from now.
func (s *Server) next(sc *store.Schedule) error {
	next, err := sc.When.Next(time.Time{}, s.clock(), s.Config.Get().Location())
	sc.Next = next
	return err
}

func addSchedule(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a scheduleArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.Repo == nil {
		return nil, errors.New("say which repository in repo")
	}
	sc := store.Schedule{On: true, Start: store.Auto}
	if _, err := s.apply(ctx, &sc, a); err != nil {
		return nil, err
	}
	if err := sc.When.Check(); err != nil {
		return nil, err
	}
	if err := s.next(&sc); err != nil {
		return nil, err
	}
	sc, err := s.Store.AddSchedule(sc)
	if err != nil {
		return nil, err
	}
	return s.scheduleView(ctx, sc, 1)
}

func editSchedule(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a scheduleArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	sc, err := s.schedule(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	// What it says is looked up before, as a repository's name may take a while and nothing else is written meanwhile.
	seen := sc
	if _, err := s.apply(ctx, &seen, a); err != nil {
		return nil, err
	}
	sc, err = s.Store.ChangeSchedule(sc.ID, func(sc *store.Schedule) error {
		was := sc.On
		timing, err := s.apply(ctx, sc, a)
		if err != nil {
			return err
		}
		if err := sc.When.Check(); err != nil {
			return err
		}
		if timing || (sc.On && !was) {
			return s.next(sc)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.scheduleView(ctx, sc, 1)
}

func switchSchedule(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
		On *bool  `json:"on"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.On == nil {
		return nil, errors.New("say on true or false")
	}
	return editSchedule(ctx, s, mustJSON(map[string]any{"id": a.ID, "on": *a.On}))
}

func runSchedule(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	sc, err := s.schedule(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	run, err := queue.Fire(s.Store, s.Config.Get(), sc.ID, s.clock(), store.ByHand)
	if err != nil {
		return nil, err
	}
	v := s.runView(run)
	out := map[string]any{"schedule": sc.ID, "run": v}
	if run.Task != "" {
		out["note"] = "get_task " + run.Task + " says how it goes"
	}
	return out, nil
}

func deleteSchedule(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	sc, err := s.schedule(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if err := s.Store.DeleteSchedule(sc.ID); err != nil {
		return nil, err
	}
	return map[string]any{"id": sc.ID, "removed": true}, nil
}

func mustJSON(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}

// scheduledRef names the scheduled task that made a task.
type scheduledRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}
