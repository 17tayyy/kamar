package queue

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// Schedules runs the scheduled tasks as each comes due: it makes its task, first in the backlog, which then starts as
// an automatic task does or waits for the user's OK. One that came due while kamar's server was off runs once when it
// is back, however many times it missed.
type Schedules struct {
	Store  *store.Store
	Config func() config.Config
	Every  time.Duration
	Say    func(string)
	now    func() time.Time
	wait   func(ctx context.Context, d time.Duration)
}

// Pass runs the scheduled tasks due at now, and sets when each comes due next.
func (s *Schedules) Pass(now time.Time) error {
	cfg := s.config()
	due, err := s.Store.DueSchedules(now)
	if err != nil {
		return err
	}
	for _, sc := range due {
		next, err := sc.When.Next(sc.Next, now, cfg.Location())
		if err != nil {
			s.say("scheduled task %s: %v", sc.Name, err)
		}
		if err := s.Store.SetScheduleNext(sc.ID, next); err != nil {
			return err
		}
		run, err := Fire(s.Store, cfg, sc.ID, now, store.ByTime)
		switch {
		case err != nil:
			s.say("scheduled task %s: %v", sc.Name, err)
		case run.Task != "":
			s.say("scheduled task %s made task %s", sc.Name, run.Task)
		default:
			s.say("scheduled task %s made no task: %s", sc.Name, run.Skipped)
		}
	}
	return nil
}

// Fire runs a scheduled task now, as its time coming or the user does: it makes its task in the repository's base with
// its gates and a pull request, or, for one of report, without either, unless the task it made before has not ended.
func Fire(st *store.Store, cfg config.Config, id string, at time.Time, by string) (store.ScheduleRun, error) {
	return st.FireSchedule(id, at, by, func(sc store.Schedule) (store.Task, error) {
		r, ok := configured(cfg, sc.Source)
		if !ok {
			return store.Task{}, fmt.Errorf("%s is no longer one of kamar's repositories", repo.Name(sc.Source))
		}
		if sc.Report {
			return store.Task{Source: r.Source, Base: r.Base, Text: sc.Text, ReportOnly: true, Machine: MachineOf(st, cfg, sc.Machine, r.Source), Placed: true}, nil
		}
		return store.Task{Source: r.Source, Base: r.Base, Text: sc.Text, Gates: gates.Parse(r.Gates), WantsPR: true,
			Machine: MachineOf(st, cfg, sc.Machine, r.Source), Placed: true}, nil
	})
}

// MachineOf is where the tasks of a scheduled task or a guard on the repository at source run, as the store keeps it on
// a task: "" for kamar's server, and any computer when the one they say does not take the repository.
func MachineOf(st *store.Store, cfg config.Config, machine, source string) string {
	switch {
	case machine == "":
		machine = cfg.Machine
	case strings.EqualFold(machine, store.ServerMachine):
		machine = ""
	}
	return st.HomeOf(machine, source)
}

func configured(cfg config.Config, source string) (config.Repo, bool) {
	for _, r := range cfg.Repos {
		if r.Source == source {
			return r, true
		}
	}
	return config.Repo{}, false
}

// Run passes every Every, 15s unless set, until ctx ends.
func (s *Schedules) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := s.Pass(s.clock()); err != nil && ctx.Err() == nil {
			s.say("running scheduled tasks: %v", err)
		}
		d := s.Every
		if d <= 0 {
			d = 15 * time.Second
		}
		if s.wait != nil {
			s.wait(ctx, d)
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
}

func (s *Schedules) config() config.Config {
	if s.Config != nil {
		return s.Config()
	}
	return config.Config{}
}

func (s *Schedules) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Schedules) say(format string, args ...any) {
	if s.Say != nil {
		s.Say(fmt.Sprintf(format, args...))
	}
}
