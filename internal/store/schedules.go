package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

// Schedule is a scheduled task: work kamar makes a task of on its own each time When comes due, in Source with Text.
// Start says how the task starts: Auto, as an automatic task of the backlog does, or Ask, once the user gives their
// OK in the Inbox. Machine is where it runs: "" for the one kamar's settings give, "server" for kamar's server, or one
// of the user's computers. Report says its tasks end with their agent's report, without gates nor a pull request. Next
// is when it comes due next, kept while it is off too.
type Schedule struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Source  string      `json:"source"`
	Text    string      `json:"text"`
	When    config.When `json:"when"`
	Start   Start       `json:"start"`
	Machine string      `json:"machine"`
	Report  bool        `json:"report"`
	On      bool        `json:"on"`
	Next    time.Time   `json:"next,omitzero"`
	Created time.Time   `json:"created"`
}

// ScheduleRun is one time a scheduled task came due, or the user ran it: the task it made, or why it made none.
type ScheduleRun struct {
	Seq      int64     `json:"seq"`
	Schedule string    `json:"schedule"`
	At       time.Time `json:"at"`
	By       string    `json:"by"`
	Task     string    `json:"task,omitempty"`
	Skipped  string    `json:"skipped,omitempty"`
}

// Who ran a scheduled task: its time coming, or the user.
const (
	ByTime = "time"
	ByHand = "hand"
)

// SkippedBefore is how the reason of a run that made no task starts when the task before it had not ended.
const SkippedBefore = "its task before, "

// ErrNoSchedule marks a scheduled task the store does not have.
var ErrNoSchedule = fmt.Errorf("%w: no such scheduled task", ErrNotFound)

// ParseScheduleStart reads how a scheduled task's tasks start: auto, the default, or ask.
func ParseScheduleStart(s string) (Start, error) {
	switch Start(strings.ToLower(strings.TrimSpace(s))) {
	case "", Auto, "automatic":
		return Auto, nil
	case Ask, "ok":
		return Ask, nil
	}
	return "", fmt.Errorf("start %q: say auto or ask", s)
}

const scheduleColumns = `id, name, source, text, timing, start_mode, machine, report, enabled, next_at, created_at`

func scanSchedule(row scanner) (Schedule, error) {
	var sc Schedule
	var timing, next, created string
	if err := row.Scan(&sc.ID, &sc.Name, &sc.Source, &sc.Text, &timing, &sc.Start, &sc.Machine, &sc.Report, &sc.On, &next, &created); err != nil {
		return sc, err
	}
	_ = json.Unmarshal([]byte(timing), &sc.When)
	sc.Next, sc.Created = parse(next), parse(created)
	return sc, nil
}

func (sc *Schedule) check() error {
	sc.Name, sc.Text = strings.TrimSpace(sc.Name), strings.TrimSpace(sc.Text)
	switch {
	case sc.Name == "":
		return errors.New("give the scheduled task a name")
	case sc.Text == "":
		return errors.New("say what the task it makes asks")
	case sc.Source == "":
		return errors.New("say which repository it works on")
	}
	if sc.Start != Ask {
		sc.Start = Auto
	}
	if err := sc.When.Check(); err != nil {
		return err
	}
	return nil
}

// AddSchedule keeps a new scheduled task, with its next time, and returns it with its id.
func (s *Store) AddSchedule(sc Schedule) (Schedule, error) {
	if err := sc.check(); err != nil {
		return sc, err
	}
	timing, err := json.Marshal(sc.When)
	if err != nil {
		return sc, err
	}
	sc.Created = time.Now().UTC().Truncate(time.Second)
	for range 5 {
		sc.ID = newID()
		_, err = s.db.Exec(`INSERT INTO schedules (`+scheduleColumns+`, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			sc.ID, sc.Name, sc.Source, sc.Text, string(timing), sc.Start, sc.Machine, sc.Report, sc.On, stampOrNone(sc.Next), stamp(sc.Created), stamp(sc.Created))
		if err == nil || !isUnique(err) {
			break
		}
	}
	return sc, err
}

// ChangeSchedule has change put on a scheduled task, as it is now, what changes of it, and keeps it: all but its id and
// when it was made. Two at once are kept both, as neither reads it while the other changes it. change may read the store
// and not write in it.
func (s *Store) ChangeSchedule(id string, change func(*Schedule) error) (Schedule, error) {
	var sc Schedule
	err := s.changing(`UPDATE schedules SET id = id WHERE id = ?`, id, ErrNoSchedule, func(tx *sql.Tx) (err error) {
		if sc, err = scanSchedule(tx.QueryRow(`SELECT `+scheduleColumns+` FROM schedules WHERE id = ?`, id)); err != nil {
			return err
		}
		if err := change(&sc); err != nil {
			return err
		}
		if err := sc.check(); err != nil {
			return err
		}
		timing, err := json.Marshal(sc.When)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE schedules SET name = ?, source = ?, text = ?, timing = ?, start_mode = ?, machine = ?, report = ?, enabled = ?, next_at = ?, updated_at = ?
			WHERE id = ?`, sc.Name, sc.Source, sc.Text, string(timing), sc.Start, sc.Machine, sc.Report, sc.On, stampOrNone(sc.Next), stamp(time.Now()), id)
		return err
	})
	return sc, err
}

// changing runs change in a transaction that holds the row lock names from its start, for what it reads of the row to be
// what it writes over, whoever else writes, in another process too.
func (s *Store) changing(lock, id string, none error, change func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(lock, id)
	if err := affected(res, err, fmt.Errorf("%w: %s", none, id)); err != nil {
		return err
	}
	if err := change(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SetScheduleNext keeps when a scheduled task comes due next.
func (s *Store) SetScheduleNext(id string, next time.Time) error {
	res, err := s.db.Exec(`UPDATE schedules SET next_at = ?, updated_at = ? WHERE id = ?`, stampOrNone(next), stamp(time.Now()), id)
	return affected(res, err, fmt.Errorf("%w: %s", ErrNoSchedule, id))
}

// GetSchedule finds a scheduled task by its id, the start of it, or its name.
func (s *Store) GetSchedule(ref string) (Schedule, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Schedule{}, ErrNoSchedule
	}
	found, err := many(s.read, `SELECT `+scheduleColumns+` FROM schedules WHERE id LIKE ? ESCAPE '\' LIMIT 2`, scanSchedule, likePrefix(ref))
	if err != nil {
		return Schedule{}, err
	}
	if len(found) == 0 {
		found, err = many(s.read, `SELECT `+scheduleColumns+` FROM schedules WHERE lower(name) = lower(?) LIMIT 2`, scanSchedule, ref)
		if err != nil {
			return Schedule{}, err
		}
	}
	switch len(found) {
	case 0:
		return Schedule{}, fmt.Errorf("%w: %s", ErrNoSchedule, ref)
	case 1:
		return found[0], nil
	}
	return Schedule{}, fmt.Errorf("more than one scheduled task is %s: give its id", ref)
}

// Schedules returns every scheduled task, the oldest first.
func (s *Store) Schedules() ([]Schedule, error) {
	return many(s.read, `SELECT `+scheduleColumns+` FROM schedules ORDER BY created_at, rowid`, scanSchedule)
}

// DueSchedules returns the scheduled tasks that are on and came due at now or before.
func (s *Store) DueSchedules(now time.Time) ([]Schedule, error) {
	return many(s.read, `SELECT `+scheduleColumns+` FROM schedules WHERE enabled = 1 AND next_at != '' AND next_at <= ? ORDER BY next_at, rowid`,
		scanSchedule, stamp(now))
}

// DeleteSchedule removes a scheduled task and its history; the tasks it made stay.
func (s *Store) DeleteSchedule(id string) error {
	res, err := s.db.Exec(`DELETE FROM schedules WHERE id = ?`, id)
	if err := affected(res, err, fmt.Errorf("%w: %s", ErrNoSchedule, id)); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM schedule_runs WHERE schedule = ?`, id)
	return err
}

// Ended says whether a task is over: done, not done, failed or cancelled.
func Ended(state State) bool {
	switch state {
	case Done, NotDone, Failed, Cancelled:
		return true
	}
	return false
}

// FireSchedule runs a scheduled task at at: it makes the task that task says, first in the backlog, unless the task its
// last run made has not ended, and keeps the run in its history either way.
func (s *Store) FireSchedule(id string, at time.Time, by string, task func(Schedule) (Task, error)) (ScheduleRun, error) {
	s.firing.Lock()
	defer s.firing.Unlock()
	sc, err := s.GetSchedule(id)
	if err != nil {
		return ScheduleRun{}, err
	}
	run := ScheduleRun{Schedule: sc.ID, At: at.UTC().Truncate(time.Second), By: by}
	var last string
	err = s.read.QueryRow(`SELECT task FROM schedule_runs WHERE schedule = ? AND task != '' ORDER BY seq DESC LIMIT 1`, sc.ID).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return run, err
	}
	if last != "" {
		if t, err := s.Glance(last); err == nil && !Ended(t.State) {
			run.Skipped = fmt.Sprintf(SkippedBefore+"%s, is %s still", t.ID, strings.ReplaceAll(string(t.State), "_", " "))
		}
	}
	if run.Skipped == "" {
		t, err := task(sc)
		if err != nil {
			run.Skipped = err.Error()
		} else {
			t.Schedule, t.State, t.Start = sc.ID, Backlog, sc.Start
			if t, err = s.Add(t); err != nil {
				return run, err
			}
			run.Task = t.ID
		}
	}
	err = s.db.QueryRow(`INSERT INTO schedule_runs (schedule, at, by, task, skipped) VALUES (?, ?, ?, ?, ?) RETURNING seq`,
		run.Schedule, stamp(run.At), run.By, run.Task, run.Skipped).Scan(&run.Seq)
	return run, err
}

const scheduleRunColumns = `seq, schedule, at, by, task, skipped`

func scanScheduleRun(row scanner) (ScheduleRun, error) {
	var r ScheduleRun
	var at string
	err := row.Scan(&r.Seq, &r.Schedule, &at, &r.By, &r.Task, &r.Skipped)
	r.At = parse(at)
	return r, err
}

// ScheduleRuns returns the latest runs of a scheduled task, newest first.
func (s *Store) ScheduleRuns(id string, limit int) ([]ScheduleRun, error) {
	return many(s.read, `SELECT `+scheduleRunColumns+` FROM schedule_runs WHERE schedule = ? ORDER BY seq DESC LIMIT ?`, scanScheduleRun, id, limit)
}

// ScheduledBy says who had a scheduled task make this one, ByHand when the user did; empty when none made it.
func (s *Store) ScheduledBy(task string) (string, error) {
	var by string
	err := s.read.QueryRow(`SELECT by FROM schedule_runs WHERE task = ? ORDER BY seq LIMIT 1`, task).Scan(&by)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return by, err
}

// Asking returns the tasks of the backlog that wait for the user's OK to start, the oldest first.
func (s *Store) Asking() ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? AND start_mode = ? ORDER BY created_at, rowid`, scanLine, Backlog, Ask)
}

func stampOrNone(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return stamp(t)
}
