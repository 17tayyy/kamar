package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Guard is what kamar does on its own when something happens in the user's repositories: the CI of a main branch goes
// red, an error tracker sees a new error, or someone else's pull request sits without activity. Repos are the sources
// it looks at, every repository of kamar's when empty. Start says what it does: make a task that starts on its own
// (Auto), one that waits for the user's OK (Ask), or only tell (Notify). Cap is how many tasks it makes a day in each
// repository. Source is the error tracker of kamar.yaml an errors guard reads, and Days how long a pull request sits
// before a stale pulls guard tells.
type Guard struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Repos   []string  `json:"repos"`
	Start   Start     `json:"start"`
	Cap     int       `json:"cap"`
	Machine string    `json:"machine"`
	On      bool      `json:"on"`
	Source  string    `json:"source,omitempty"`
	Days    int       `json:"days,omitempty"`
	Created time.Time `json:"created"`
}

// The kinds of guard, by what sets them off.
const (
	GuardCI     = "ci"
	GuardErrors = "errors"
	GuardStale  = "stale_pulls"
)

// GuardKinds are the kinds of guard, in the order the apps show them.
var GuardKinds = []string{GuardCI, GuardErrors, GuardStale}

// Notify is a guard that only tells the user, with no task.
const Notify Start = "notify"

// What a guard's defaults are, and its bounds.
const (
	DefaultCICap     = 1
	DefaultErrorsCap = 3
	DefaultStaleDays = 3
	MaxGuardCap      = 20
	MaxStaleDays     = 90
)

// GuardRun is one time a guard went off: what about, in which repository ("owner/name"), and what it did. Key names
// what set it off, so that the same thing sets it off once.
type GuardRun struct {
	Seq     int64     `json:"seq"`
	Guard   string    `json:"guard"`
	At      time.Time `json:"at"`
	Repo    string    `json:"repo,omitempty"`
	Key     string    `json:"key"`
	Outcome string    `json:"outcome"`
	Subject string    `json:"subject,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	// Who is whose it is, such as the author of a pull request.
	Who  string `json:"who,omitempty"`
	URL  string `json:"url,omitempty"`
	Task string `json:"task,omitempty"`
	// Incident groups the runs of an errors guard that one investigation looks into: the key of its first run, for
	// every run of it. Cause is what set an errors guard off (CauseNew, CauseRegression or CauseBurst), Issue the
	// tracker's issue as "tracker:id", and Seen when the tracker saw what set it off.
	Incident string    `json:"incident,omitempty"`
	Cause    string    `json:"cause,omitempty"`
	Issue    string    `json:"issue,omitempty"`
	Seen     time.Time `json:"seen,omitzero"`
	// Data is what the guard keeps to make the run's task later, as JSON of its own.
	Data string `json:"-"`
	// TaskedAt is when its task was made, which is later than At for a run that waited for the cap.
	TaskedAt time.Time `json:"tasked_at,omitzero"`
	// ReopenedAt is when a run that had joined an incident became the first of one of its own.
	ReopenedAt time.Time `json:"-"`
}

// What set an errors guard off.
const (
	// CauseNew is an error the tracker had not seen before.
	CauseNew = "new"
	// CauseRegression is an error that was resolved and happened again.
	CauseRegression = "regression"
	// CauseBurst is an open error that happened more in an hour than in the whole day before.
	CauseBurst = "burst"
)

// What a guard did when it went off.
const (
	// GuardTask made a task, Task.
	GuardTask = "task"
	// GuardFlaky saw the CI pass when it ran again what failed: no task.
	GuardFlaky = "flaky"
	// GuardBilling saw GitHub not start the CI for the account's billing: it only tells.
	GuardBilling = "billing"
	// GuardTold only tells, as the guard says.
	GuardTold = "told"
	// GuardCapped would have made a task, but the guard made as many as it makes a day there.
	GuardCapped = "capped"
	// GuardWaiting would make a task, but the guard made as many as it makes a day there: it makes it, with the rest of
	// its incident, once the cap allows, in the order they came.
	GuardWaiting = "waiting"
	// GuardAdded joined the task of its incident, Task, which an earlier run made.
	GuardAdded = "added"
)

// ErrNoGuard marks a guard the store does not have.
var ErrNoGuard = fmt.Errorf("%w: no such guard", ErrNotFound)

// ParseGuardStart reads how a guard acts: auto, ask or notify.
func ParseGuardStart(s string) (Start, error) {
	switch Start(strings.ToLower(strings.TrimSpace(s))) {
	case Auto, "automatic":
		return Auto, nil
	case Ask, "ok":
		return Ask, nil
	case Notify, "tell", "only tell":
		return Notify, nil
	}
	return "", fmt.Errorf("start %q: say auto, ask or notify", s)
}

// NewGuard is a guard of kind with what it does unless the user says otherwise.
func NewGuard(kind string) Guard {
	g := Guard{Kind: kind, On: true, Repos: []string{}}
	switch kind {
	case GuardCI:
		g.Start, g.Cap = Auto, DefaultCICap
	case GuardErrors:
		g.Start, g.Cap = Ask, DefaultErrorsCap
	case GuardStale:
		g.Start, g.Days = Notify, DefaultStaleDays
	}
	return g
}

func (g *Guard) check() error {
	g.Name, g.Source = strings.TrimSpace(g.Name), strings.TrimSpace(g.Source)
	if g.Repos == nil {
		g.Repos = []string{}
	}
	slices.Sort(g.Repos)
	g.Repos = slices.Compact(g.Repos)
	if g.Kind == GuardStale {
		// Someone else's pull request is theirs: kamar only tells.
		g.Start = Notify
	}
	switch {
	case g.Name == "":
		return errors.New("give the guard a name")
	case !slices.Contains(GuardKinds, g.Kind):
		return fmt.Errorf("kind %q: say %s", g.Kind, strings.Join(GuardKinds, ", "))
	case g.Start != Auto && g.Start != Ask && g.Start != Notify:
		return fmt.Errorf("start %q: say auto, ask or notify", g.Start)
	}
	switch g.Kind {
	case GuardErrors:
		if g.Source == "" {
			return errors.New("say which error tracker of kamar.yaml it reads")
		}
		if len(g.Repos) != 1 {
			return errors.New("say the one repository the tasks of its errors work on")
		}
		g.Days = 0
	case GuardStale:
		g.Cap, g.Source = 0, ""
		if g.Days == 0 {
			g.Days = DefaultStaleDays
		}
		if g.Days < 1 || g.Days > MaxStaleDays {
			return fmt.Errorf("a pull request sits 1 to %d days before the guard tells", MaxStaleDays)
		}
	case GuardCI:
		g.Source, g.Days = "", 0
	}
	if g.Kind != GuardStale {
		if g.Cap == 0 {
			g.Cap = NewGuard(g.Kind).Cap
		}
		if g.Cap < 1 || g.Cap > MaxGuardCap {
			return fmt.Errorf("a guard makes 1 to %d tasks a day in each repository", MaxGuardCap)
		}
	}
	return nil
}

type guardOptions struct {
	Source string `json:"source,omitempty"`
	Days   int    `json:"days,omitempty"`
}

const guardColumns = `id, name, kind, repos, start_mode, cap, machine, enabled, options, created_at`

func scanGuard(row scanner) (Guard, error) {
	var g Guard
	var repos, options, created string
	if err := row.Scan(&g.ID, &g.Name, &g.Kind, &repos, &g.Start, &g.Cap, &g.Machine, &g.On, &options, &created); err != nil {
		return g, err
	}
	_ = json.Unmarshal([]byte(repos), &g.Repos)
	if g.Repos == nil {
		g.Repos = []string{}
	}
	var o guardOptions
	_ = json.Unmarshal([]byte(options), &o)
	g.Source, g.Days, g.Created = o.Source, o.Days, parse(created)
	return g, nil
}

func (g Guard) columns() (repos, options string) {
	r, _ := json.Marshal(g.Repos)
	o, _ := json.Marshal(guardOptions{Source: g.Source, Days: g.Days})
	return string(r), string(o)
}

// AddGuard keeps a new guard and returns it with its id.
func (s *Store) AddGuard(g Guard) (Guard, error) {
	if err := g.check(); err != nil {
		return g, err
	}
	repos, options := g.columns()
	g.Created = time.Now().UTC().Truncate(time.Second)
	var err error
	for range 5 {
		g.ID = newID()
		_, err = s.db.Exec(`INSERT INTO guards (`+guardColumns+`, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			g.ID, g.Name, g.Kind, repos, g.Start, g.Cap, g.Machine, g.On, options, stamp(g.Created), stamp(g.Created))
		if err == nil || !isUnique(err) {
			break
		}
	}
	return g, err
}

// ChangeGuard has change put on a guard, as it is now, what changes of it, and keeps it: all but its id, its kind and
// when it was made. Two at once are kept both, as those of ChangeSchedule.
func (s *Store) ChangeGuard(id string, change func(*Guard) error) (Guard, error) {
	var g Guard
	err := s.changing(`UPDATE guards SET id = id WHERE id = ?`, id, ErrNoGuard, func(tx *sql.Tx) (err error) {
		if g, err = scanGuard(tx.QueryRow(`SELECT `+guardColumns+` FROM guards WHERE id = ?`, id)); err != nil {
			return err
		}
		if err := change(&g); err != nil {
			return err
		}
		if err := g.check(); err != nil {
			return err
		}
		repos, options := g.columns()
		_, err = tx.Exec(`UPDATE guards SET name = ?, repos = ?, start_mode = ?, cap = ?, machine = ?, enabled = ?, options = ?, updated_at = ?
			WHERE id = ?`, g.Name, repos, g.Start, g.Cap, g.Machine, g.On, options, stamp(time.Now()), id)
		return err
	})
	return g, err
}

// GetGuard finds a guard by its id, the start of it, or its name.
func (s *Store) GetGuard(ref string) (Guard, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Guard{}, ErrNoGuard
	}
	found, err := many(s.read, `SELECT `+guardColumns+` FROM guards WHERE id LIKE ? ESCAPE '\' LIMIT 2`, scanGuard, likePrefix(ref))
	if err != nil {
		return Guard{}, err
	}
	if len(found) == 0 {
		if found, err = many(s.read, `SELECT `+guardColumns+` FROM guards WHERE lower(name) = lower(?) LIMIT 2`, scanGuard, ref); err != nil {
			return Guard{}, err
		}
	}
	switch len(found) {
	case 0:
		return Guard{}, fmt.Errorf("%w: %s", ErrNoGuard, ref)
	case 1:
		return found[0], nil
	}
	return Guard{}, fmt.Errorf("more than one guard is %s: give its id", ref)
}

// Guards returns every guard, the oldest first.
func (s *Store) Guards() ([]Guard, error) {
	return many(s.read, `SELECT `+guardColumns+` FROM guards ORDER BY created_at, rowid`, scanGuard)
}

// DeleteGuard removes a guard and its history; the tasks it made stay.
func (s *Store) DeleteGuard(id string) error {
	res, err := s.db.Exec(`DELETE FROM guards WHERE id = ?`, id)
	if err := affected(res, err, fmt.Errorf("%w: %s", ErrNoGuard, id)); err != nil {
		return err
	}
	if _, err = s.db.Exec(`DELETE FROM guard_runs WHERE guard = ?`, id); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM guard_counts WHERE guard = ?`, id)
	return err
}

// GuardSaw says whether a guard already went off for what key names.
func (s *Store) GuardSaw(guard, key string) (bool, error) {
	var n int
	err := s.read.QueryRow(`SELECT COUNT(*) FROM guard_runs WHERE guard = ? AND key = ?`, guard, key).Scan(&n)
	return n > 0, err
}

// GuardTasksSince is how many tasks a guard made in a repository since since: one for each task, however many runs of
// an incident joined it, counted when it was made.
func (s *Store) GuardTasksSince(guard, repo string, since time.Time) (int, error) {
	var n int
	err := s.read.QueryRow(`SELECT COUNT(DISTINCT task) FROM guard_runs WHERE guard = ? AND repo = ? AND task != ''
		AND (CASE WHEN tasked_at != '' THEN tasked_at ELSE at END) >= ?`, guard, repo, stamp(since)).Scan(&n)
	return n, err
}

// FireGuard keeps that a guard went off, once for each key: it makes task, when it is given and the guard made fewer
// than its cap of tasks in the run's repository since since, first in the backlog and starting as the guard says.
// Over the cap, it keeps the run as capped. It reports false, keeping nothing, when the key went off before.
func (s *Store) FireGuard(g Guard, run GuardRun, task *Task, since time.Time) (GuardRun, bool, error) {
	s.firing.Lock()
	defer s.firing.Unlock()
	return s.fireGuard(g, run, task, since, false)
}

// OpenIncident keeps that an errors guard went off for the first run of an incident, as FireGuard does, but what is over
// the cap waits instead of being dropped: it is kept as GuardWaiting, with its Data, and so is every incident that
// comes while others wait, so that StartIncident makes their tasks in the order they came.
func (s *Store) OpenIncident(g Guard, run GuardRun, task *Task, since time.Time) (GuardRun, bool, error) {
	s.firing.Lock()
	defer s.firing.Unlock()
	run.Incident = run.Key
	return s.fireGuard(g, run, task, since, true)
}

func (s *Store) fireGuard(g Guard, run GuardRun, task *Task, since time.Time, wait bool) (GuardRun, bool, error) {
	run.Guard = g.ID
	run.At = run.At.UTC().Truncate(time.Second)
	if seen, err := s.GuardSaw(g.ID, run.Key); err != nil || seen {
		return run, false, err
	}
	if task != nil {
		made, err := s.GuardTasksSince(g.ID, run.Repo, since)
		if err != nil {
			return run, false, err
		}
		waiting := 0
		if wait {
			if err := s.read.QueryRow(`SELECT COUNT(*) FROM guard_runs WHERE guard = ? AND repo = ? AND outcome = ?`, g.ID, run.Repo, GuardWaiting).Scan(&waiting); err != nil {
				return run, false, err
			}
		}
		switch {
		case wait && (made >= g.Cap || waiting > 0):
			run.Outcome = GuardWaiting
		case made >= g.Cap:
			run.Outcome = GuardCapped
		default:
			if run.Task, err = s.addGuardTask(g, *task); err != nil {
				return run, false, err
			}
			run.Outcome, run.TaskedAt = GuardTask, run.At
		}
	}
	return s.insertRun(run)
}

func (s *Store) addGuardTask(g Guard, t Task) (string, error) {
	t.Guard, t.State, t.Start = g.ID, Backlog, g.Start
	t, err := s.Add(t)
	return t.ID, err
}

func (s *Store) insertRun(run GuardRun) (GuardRun, bool, error) {
	err := s.db.QueryRow(`INSERT INTO guard_runs (guard, at, repo, key, outcome, subject, detail, who, url, task, incident, cause, issue, seen, data, tasked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`,
		run.Guard, stamp(run.At), run.Repo, run.Key, run.Outcome, run.Subject, run.Detail, run.Who, run.URL, run.Task,
		run.Incident, run.Cause, run.Issue, stampOrNone(run.Seen), run.Data, stampOrNone(run.TaskedAt)).Scan(&run.Seq)
	return run, err == nil, err
}

// JoinIncident keeps that an errors guard went off for a run of the incident whose first run is head: it waits with the
// incident while the incident waits for the cap, and joins its task once it has one. It reports false, keeping
// nothing, when the key went off before.
func (s *Store) JoinIncident(g Guard, run GuardRun, head GuardRun) (GuardRun, bool, error) {
	s.firing.Lock()
	defer s.firing.Unlock()
	run.Guard, run.Incident = g.ID, head.Incident
	run.At = run.At.UTC().Truncate(time.Second)
	if seen, err := s.GuardSaw(g.ID, run.Key); err != nil || seen {
		return run, false, err
	}
	// The head may have got its task since the caller read it.
	var outcome, task string
	if err := s.read.QueryRow(`SELECT outcome, task FROM guard_runs WHERE guard = ? AND key = ?`, g.ID, head.Incident).Scan(&outcome, &task); err != nil {
		return run, false, err
	}
	run.Outcome, run.Task = GuardAdded, task
	if outcome == GuardWaiting {
		run.Outcome, run.Task = GuardWaiting, ""
	}
	return s.insertRun(run)
}

// IncidentNear is the first run of the latest incident of a guard with a new error the tracker saw within window of
// seen, if there is one.
func (s *Store) IncidentNear(guard string, seen time.Time, window time.Duration) (GuardRun, bool, error) {
	found, err := many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? AND key = (
		SELECT incident FROM guard_runs WHERE guard = ? AND cause = ? AND incident != '' AND seen != '' AND seen >= ? AND seen <= ?
		ORDER BY seen DESC, seq DESC LIMIT 1)`, scanGuardRun, guard, guard, CauseNew, stamp(seen.Add(-window)), stamp(seen.Add(window)))
	if err != nil || len(found) == 0 {
		return GuardRun{}, false, err
	}
	return found[0], true, nil
}

// IncidentRuns are the runs of a guard's incident, the first first.
func (s *Store) IncidentRuns(guard, incident string) ([]GuardRun, error) {
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? AND incident = ? ORDER BY seq`, scanGuardRun, guard, incident)
}

// WaitingIncidents are the incidents of a guard that wait for its cap, by their first run, in the order they came.
func (s *Store) WaitingIncidents(guard string) ([]GuardRun, error) {
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? AND outcome = ? AND key = incident ORDER BY seq`,
		scanGuardRun, guard, GuardWaiting)
}

// GuardToldRuns are the runs of a guard that joined a running task by telling its agent, in message Told of their Data,
// and that kamar did not settle yet: whether the agent read it.
func (s *Store) GuardToldRuns(guard string) ([]GuardRun, error) {
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? AND outcome = ? AND data != '' AND json_valid(data)
		AND COALESCE(json_extract(data, '$.told'), 0) > 0 ORDER BY seq`, scanGuardRun, guard, GuardAdded)
}

// SetGuardRunData rewrites what a run keeps to act on it later.
func (s *Store) SetGuardRunData(seq int64, data string) error {
	_, err := s.db.Exec(`UPDATE guard_runs SET data = ? WHERE seq = ?`, data, seq)
	return err
}

// ReopenIncident makes a run that joined an incident the first of one of its own, as OpenIncident does a new one: it
// makes task, or waits for the cap, and keeps data as what it acts on.
func (s *Store) ReopenIncident(g Guard, run GuardRun, task Task, at, since time.Time, data string) (GuardRun, error) {
	s.firing.Lock()
	defer s.firing.Unlock()
	made, err := s.GuardTasksSince(g.ID, run.Repo, since)
	if err != nil {
		return run, err
	}
	var waiting int
	if err := s.read.QueryRow(`SELECT COUNT(*) FROM guard_runs WHERE guard = ? AND repo = ? AND outcome = ?`, g.ID, run.Repo, GuardWaiting).Scan(&waiting); err != nil {
		return run, err
	}
	run.ReopenedAt = at.UTC().Truncate(time.Second)
	run.Incident, run.Data, run.Task, run.TaskedAt, run.Outcome = run.Key, data, "", time.Time{}, GuardWaiting
	if made < g.Cap && waiting == 0 {
		if run.Task, err = s.addGuardTask(g, task); err != nil {
			return run, err
		}
		run.Outcome, run.TaskedAt = GuardTask, run.ReopenedAt
	}
	_, err = s.db.Exec(`UPDATE guard_runs SET incident = ?, outcome = ?, task = ?, tasked_at = ?, reopened_at = ?, data = ? WHERE seq = ?`,
		run.Incident, run.Outcome, run.Task, stampOrNone(run.TaskedAt), stamp(run.ReopenedAt), run.Data, run.Seq)
	return run, err
}

// GuardWaitingRuns are the runs of a guard that wait for its cap, in the order it makes their tasks.
func (s *Store) GuardWaitingRuns(guard string) ([]GuardRun, error) {
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? AND outcome = ? ORDER BY seq`, scanGuardRun, guard, GuardWaiting)
}

// StartIncident makes task for an incident that waits for the cap, when the guard made fewer than its cap of tasks in
// the incident's repository since since: every run of the incident then has it, the first as GuardTask and the rest as
// GuardAdded. It says whether it made it.
func (s *Store) StartIncident(g Guard, head GuardRun, task Task, at, since time.Time) (string, bool, error) {
	s.firing.Lock()
	defer s.firing.Unlock()
	made, err := s.GuardTasksSince(g.ID, head.Repo, since)
	if err != nil || made >= g.Cap {
		return "", false, err
	}
	var outcome string
	if err := s.read.QueryRow(`SELECT outcome FROM guard_runs WHERE guard = ? AND key = ?`, g.ID, head.Incident).Scan(&outcome); err != nil || outcome != GuardWaiting {
		return "", false, err
	}
	id, err := s.addGuardTask(g, task)
	if err != nil {
		return "", false, err
	}
	_, err = s.db.Exec(`UPDATE guard_runs SET outcome = CASE WHEN key = incident THEN ? ELSE ? END, task = ?, tasked_at = ?
		WHERE guard = ? AND incident = ? AND outcome = ?`, GuardTask, GuardAdded, id, stamp(at), g.ID, head.Incident, GuardWaiting)
	return id, err == nil, err
}

// LastGuardRunOf is the latest run of a guard for a tracker's issue, "tracker:id", that cause set off, or any cause
// when cause is empty.
func (s *Store) LastGuardRunOf(guard, issue, cause string) (GuardRun, bool, error) {
	found, err := many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? AND issue = ? AND (? = '' OR cause = ?) ORDER BY seq DESC LIMIT 1`,
		scanGuardRun, guard, issue, cause, cause)
	if err != nil || len(found) == 0 {
		return GuardRun{}, false, err
	}
	return found[0], true, nil
}

// SetGuardTaskText rewrites what a task a guard made asks, while it waits to run, when it still asks was: a task the
// user edited keeps what they wrote. One queued to start anew does, with no lease for StillRuns to have a run that does
// not know the new text go on. It says whether it did.
func (s *Store) SetGuardTaskText(id, was, text string) (bool, error) {
	res, err := s.db.Exec(`UPDATE tasks SET text = ?, lease = '' WHERE id = ? AND text = ? AND guard != '' AND state IN (?, ?)`, text, id, was, Backlog, Queued)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// AddToGuardTask adds more to what a task a guard made asks, at its end, while it waits to run, as SetGuardTaskText
// does. It says whether it did.
func (s *Store) AddToGuardTask(id, more string) (bool, error) {
	res, err := s.db.Exec(`UPDATE tasks SET text = text || ?, lease = '' WHERE id = ? AND guard != '' AND state IN (?, ?)`, more, id, Backlog, Queued)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// countsKept is how long a guard keeps how many events each issue had, and countEvery how often it keeps it: enough
// to tell an hour from the day before it, however often the guard looks.
const (
	countsKept = 50 * time.Hour
	countEvery = 30 * time.Minute
)

// KeepGuardCounts keeps how many events each issue of a guard's tracker had at at, by "tracker:id", unless it kept one
// of the issue in the last countEvery, and forgets the counts older than countsKept.
func (s *Store) KeepGuardCounts(guard string, at time.Time, counts map[string]int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for issue, n := range counts {
		if _, err := tx.Exec(`INSERT INTO guard_counts (guard, issue, at, count) SELECT ?, ?, ?, ?
			WHERE NOT EXISTS (SELECT 1 FROM guard_counts WHERE guard = ? AND issue = ? AND at > ?)`,
			guard, issue, stamp(at), n, guard, issue, stamp(at.Add(-countEvery))); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM guard_counts WHERE guard = ? AND at < ?`, guard, stamp(at.Add(-countsKept))); err != nil {
		return err
	}
	return tx.Commit()
}

// GuardCountAt is how many events an issue of a guard's tracker had, as the latest count kept at or before at says,
// and when that was.
func (s *Store) GuardCountAt(guard, issue string, at time.Time) (int, time.Time, bool, error) {
	var n int
	var when string
	err := s.read.QueryRow(`SELECT count, at FROM guard_counts WHERE guard = ? AND issue = ? AND at <= ? ORDER BY at DESC LIMIT 1`,
		guard, issue, stamp(at)).Scan(&n, &when)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, false, nil
	}
	return n, parse(when), err == nil, err
}

const guardRunColumns = `seq, guard, at, repo, key, outcome, subject, detail, who, url, task, incident, cause, issue, seen, data, tasked_at, reopened_at`

func scanGuardRun(row scanner) (GuardRun, error) {
	var r GuardRun
	var at, seen, tasked, reopened string
	err := row.Scan(&r.Seq, &r.Guard, &at, &r.Repo, &r.Key, &r.Outcome, &r.Subject, &r.Detail, &r.Who, &r.URL, &r.Task,
		&r.Incident, &r.Cause, &r.Issue, &seen, &r.Data, &tasked, &reopened)
	r.At, r.Seen, r.TaskedAt, r.ReopenedAt = parse(at), parse(seen), parse(tasked), parse(reopened)
	return r, err
}

// GuardRuns returns the latest times a guard went off, newest first.
func (s *Store) GuardRuns(id string, limit int) ([]GuardRun, error) {
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? ORDER BY seq DESC LIMIT ?`, scanGuardRun, id, limit)
}

// GuardRunsSince returns the times any guard went off after since, oldest first.
func (s *Store) GuardRunsSince(since time.Time) ([]GuardRun, error) {
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE at >= ? ORDER BY seq`, scanGuardRun, stamp(since))
}

// GuardNewsSince returns the times any guard went off after since, and those that became an incident of their own then,
// oldest first.
func (s *Store) GuardNewsSince(since time.Time) ([]GuardRun, error) {
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE at >= ? OR reopened_at >= ? ORDER BY seq`, scanGuardRun, stamp(since), stamp(since))
}

// Watches says whether a guard looks at a repository, by its source.
func (g Guard) Watches(source string) bool {
	return len(g.Repos) == 0 || slices.Contains(g.Repos, source)
}
