package store

import (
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
}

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

// UpdateGuard changes all a guard says but its id, its kind and when it was made.
func (s *Store) UpdateGuard(g Guard) error {
	if err := g.check(); err != nil {
		return err
	}
	repos, options := g.columns()
	res, err := s.db.Exec(`UPDATE guards SET name = ?, repos = ?, start_mode = ?, cap = ?, machine = ?, enabled = ?, options = ?, updated_at = ?
		WHERE id = ?`, g.Name, repos, g.Start, g.Cap, g.Machine, g.On, options, stamp(time.Now()), g.ID)
	return affected(res, err, fmt.Errorf("%w: %s", ErrNoGuard, g.ID))
}

// GetGuard finds a guard by its id, the start of it, or its name.
func (s *Store) GetGuard(ref string) (Guard, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Guard{}, ErrNoGuard
	}
	found, err := many(s.db, `SELECT `+guardColumns+` FROM guards WHERE id LIKE ? ESCAPE '\' LIMIT 2`, scanGuard, likePrefix(ref))
	if err != nil {
		return Guard{}, err
	}
	if len(found) == 0 {
		if found, err = many(s.db, `SELECT `+guardColumns+` FROM guards WHERE lower(name) = lower(?) LIMIT 2`, scanGuard, ref); err != nil {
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
	return many(s.db, `SELECT `+guardColumns+` FROM guards ORDER BY created_at, rowid`, scanGuard)
}

// DeleteGuard removes a guard and its history; the tasks it made stay.
func (s *Store) DeleteGuard(id string) error {
	res, err := s.db.Exec(`DELETE FROM guards WHERE id = ?`, id)
	if err := affected(res, err, fmt.Errorf("%w: %s", ErrNoGuard, id)); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM guard_runs WHERE guard = ?`, id)
	return err
}

// GuardSaw says whether a guard already went off for what key names.
func (s *Store) GuardSaw(guard, key string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM guard_runs WHERE guard = ? AND key = ?`, guard, key).Scan(&n)
	return n > 0, err
}

// GuardTasksSince is how many tasks a guard made in a repository since since.
func (s *Store) GuardTasksSince(guard, repo string, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM guard_runs WHERE guard = ? AND repo = ? AND task != '' AND at >= ?`, guard, repo, stamp(since)).Scan(&n)
	return n, err
}

// FireGuard keeps that a guard went off, once for each key: it makes task, when it is given and the guard made fewer
// than its cap of tasks in the run's repository since since, first in the backlog and starting as the guard says.
// Over the cap, it keeps the run as capped. It reports false, keeping nothing, when the key went off before.
func (s *Store) FireGuard(g Guard, run GuardRun, task *Task, since time.Time) (GuardRun, bool, error) {
	s.firing.Lock()
	defer s.firing.Unlock()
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
		if made >= g.Cap {
			run.Outcome = GuardCapped
		} else {
			t := *task
			t.Guard, t.State, t.Start = g.ID, Backlog, g.Start
			if t, err = s.Add(t); err != nil {
				return run, false, err
			}
			run.Outcome, run.Task = GuardTask, t.ID
		}
	}
	err := s.db.QueryRow(`INSERT INTO guard_runs (guard, at, repo, key, outcome, subject, detail, who, url, task) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`,
		run.Guard, stamp(run.At), run.Repo, run.Key, run.Outcome, run.Subject, run.Detail, run.Who, run.URL, run.Task).Scan(&run.Seq)
	return run, err == nil, err
}

const guardRunColumns = `seq, guard, at, repo, key, outcome, subject, detail, who, url, task`

func scanGuardRun(row scanner) (GuardRun, error) {
	var r GuardRun
	var at string
	err := row.Scan(&r.Seq, &r.Guard, &at, &r.Repo, &r.Key, &r.Outcome, &r.Subject, &r.Detail, &r.Who, &r.URL, &r.Task)
	r.At = parse(at)
	return r, err
}

// GuardRuns returns the latest times a guard went off, newest first.
func (s *Store) GuardRuns(id string, limit int) ([]GuardRun, error) {
	return many(s.db, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? ORDER BY seq DESC LIMIT ?`, scanGuardRun, id, limit)
}

// GuardRunsSince returns the times any guard went off after since, oldest first.
func (s *Store) GuardRunsSince(since time.Time) ([]GuardRun, error) {
	return many(s.db, `SELECT `+guardRunColumns+` FROM guard_runs WHERE at >= ? ORDER BY seq`, scanGuardRun, stamp(since))
}

// Watches says whether a guard looks at a repository, by its source.
func (g Guard) Watches(source string) bool {
	return len(g.Repos) == 0 || slices.Contains(g.Repos, source)
}
