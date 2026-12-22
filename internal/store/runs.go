package store

import "time"

// AnyRun is one run of a scheduled task or one time a guard went off: Schedule or Guard, the other nil.
type AnyRun struct {
	Schedule *ScheduleRun
	Guard    *GuardRun
}

// RunMark is where a run is among those of every scheduled task and guard, for the ones after it.
type RunMark struct {
	At    time.Time
	Guard bool
	Seq   int64
}

// Mark is where r is among the runs of every scheduled task and guard.
func (r AnyRun) Mark() RunMark {
	if r.Guard != nil {
		return RunMark{At: r.Guard.At, Guard: true, Seq: r.Guard.Seq}
	}
	return RunMark{At: r.Schedule.At, Seq: r.Schedule.Seq}
}

// before says whether m goes before n: the newest first, and at the same second the guards' first and the latest kept
// first.
func (m RunMark) before(n RunMark) bool {
	switch {
	case !m.At.Equal(n.At):
		return m.At.After(n.At)
	case m.Guard != n.Guard:
		return m.Guard
	}
	return m.Seq > n.Seq
}

// LatestRuns returns the runs of every scheduled task and guard together, the newest first: the first limit of them, or
// those that follow after.
func (s *Store) LatestRuns(after *RunMark, limit int) ([]AnyRun, error) {
	// The runs of one table at the mark's second go before or after it whole, unless they are of its own table.
	until := func(guard bool) (string, int64) {
		switch {
		case after == nil:
			return "~", 0
		case guard == after.Guard:
			return stamp(after.At), after.Seq
		case after.Guard:
			return stamp(after.At), 1<<63 - 1
		}
		return stamp(after.At), 0
	}
	at, seq := until(false)
	schedules, err := many(s.read, `SELECT `+scheduleRunColumns+` FROM schedule_runs WHERE at < ? OR (at = ? AND seq < ?) ORDER BY at DESC, seq DESC LIMIT ?`,
		scanScheduleRun, at, at, seq, limit)
	if err != nil {
		return nil, err
	}
	at, seq = until(true)
	guards, err := many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE at < ? OR (at = ? AND seq < ?) ORDER BY at DESC, seq DESC LIMIT ?`,
		scanGuardRun, at, at, seq, limit)
	if err != nil {
		return nil, err
	}
	var out []AnyRun
	for len(out) < limit && len(schedules)+len(guards) > 0 {
		if len(guards) > 0 && (len(schedules) == 0 || (AnyRun{Guard: &guards[0]}).Mark().before(AnyRun{Schedule: &schedules[0]}.Mark())) {
			out, guards = append(out, AnyRun{Guard: &guards[0]}), guards[1:]
			continue
		}
		out, schedules = append(out, AnyRun{Schedule: &schedules[0]}), schedules[1:]
	}
	return out, nil
}
