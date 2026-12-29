package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// AnyMachine is the Machine of a task no computer has yet: the first in the user's order that is on, has a free slot
// and takes its repository runs it, and from then on the task is that computer's.
const AnyMachine = "any"

// ServerMachine names kamar's server wherever an empty name would say nothing.
const ServerMachine = "server"

// MachineKey is a task's Machine with a name for kamar's server too.
func MachineKey(machine string) string { return cmp.Or(machine, ServerMachine) }

func machineOfKey(key string) string {
	if key == ServerMachine {
		return ""
	}
	return key
}

// LastRanOn is where the task that started last ran, ServerMachine for kamar's server; empty before any.
func (s *Store) LastRanOn() (string, error) {
	var on string
	err := s.read.QueryRow(`SELECT ran_on FROM tasks WHERE started_at != '' AND ran_on != '' ORDER BY started_at DESC, rowid DESC LIMIT 1`).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return on, err
}

// Place is kamar's server or one of the user's computers as somewhere to run tasks, in the user's order.
type Place struct {
	Name string
	// Repos are the sources of the repositories whose tasks it takes; nil takes every one.
	Repos []string
	// On says it takes tasks now: it is on, not paused, has room on its disk, and is not about to update kamar.
	On bool
	// Paused says the user paused it: it starts no task, not even its own.
	Paused bool
	// NoRoom says it is on with no room on its disk for new work: it starts no task until it has it, not even its own.
	NoRoom bool
	// Updating says it takes no new tasks until it updates kamar.
	Updating bool
	Slots    int
	Running  int
	// AnyToo says it runs the tasks of any computer too.
	AnyToo bool
	// Stays says its kamar is of before tasks changed computer: it cannot go on with one that another worked on.
	Stays bool
	// NoReviews says its kamar is of before the reviews of pull requests: it runs none.
	NoReviews bool
}

// StaysWorker is the flag that keeps, by computer, the version of a kamar worker there of before tasks changed computer,
// which loses one that another worked on: such a task waits until it is updated.
func StaysWorker(machine string) string { return "stays-worker:" + machine }

// Takes says whether it runs tasks of the repository at source.
func (p Place) Takes(source string) bool { return p.Repos == nil || slices.Contains(p.Repos, source) }

// TakesAny says whether it runs a task of the repository at source that any computer may run. Every computer does as it
// comes, but for kamar's server, which does only once Settings give it the repository, or every one, or when there is no
// other computer. It is so on purpose: the agents and the checks of a task can use up the memory of the machine that
// serves kamar, and a task that waits for a computer is better than one that fails there.
func (p Place) TakesAny(source string) bool { return p.AnyToo && p.Takes(source) }

// Follows says whether it can go on with a task that ranOn, as MachineKey names it, has the worktree of, empty for one
// that never ran, and that anew starts with a new agent.
func (p Place) Follows(ranOn string, anew bool) bool {
	return !p.Stays || !anew && (ranOn == "" || ranOn == p.Name)
}

// Free says whether it can start a task now.
func (p Place) Free() bool { return p.On && p.Running < p.Slots }

// full says whether one of the user's computers has no slot left, as when a check took it while the computer's claim,
// which counted its slots before, waited for a task. Kamar's server claims only with an agent free.
func (p Place) full() bool { return p.Name != ServerMachine && p.Running >= p.Slots }

// serverSlots is the flag with how many tasks kamar's server runs at once.
const serverSlots = "server-slots"

// SetServerSlots keeps how many tasks kamar's server runs at once.
func (s *Store) SetServerSlots(n int) error {
	if was, _, err := s.Flag(serverSlots); err == nil && was == strconv.Itoa(n) {
		return nil
	}
	return s.SetFlag(serverSlots, strconv.Itoa(n))
}

// Places are kamar's server and the user's computers that run tasks, as they are at now, in the user's order: those
// they placed first, then the rest by name, and kamar's server last.
func (s *Store) Places(now time.Time) ([]Place, error) {
	type setting struct {
		name, repos string
		position    int
	}
	rows, err := many(s.read, `SELECT name, repos, position FROM machine_places`, func(row scanner) (setting, error) {
		var x setting
		return x, row.Scan(&x.name, &x.repos, &x.position)
	})
	if err != nil {
		return nil, err
	}
	set := map[string]setting{}
	for _, x := range rows {
		set[x.name] = x
	}
	type count struct {
		machine string
		n       int
	}
	counts, err := many(s.read, `SELECT machine, count(*) FROM tasks WHERE state = ? GROUP BY machine
		UNION ALL SELECT machine, count(*) FROM merge_checks WHERE done = 0 AND worker != '' GROUP BY machine`, func(row scanner) (count, error) {
		var c count
		return c, row.Scan(&c.machine, &c.n)
	}, Running)
	if err != nil {
		return nil, err
	}
	running := map[string]int{}
	for _, c := range counts {
		running[c.machine] += c.n
	}
	machines, err := many(s.read, `SELECT machine, id, slots, asked_at, updating FROM devices WHERE machine != '' AND (slots > 0 OR updating != 0) ORDER BY machine`,
		func(row scanner) (Machine, error) {
			var m Machine
			var asked string
			err := row.Scan(&m.Name, &m.Device, &m.Slots, &asked, &m.Updating)
			m.Seen = parse(asked)
			return m, err
		})
	if err != nil {
		return nil, err
	}
	rooms, err := s.NoRooms()
	if err != nil {
		return nil, err
	}
	var out []Place
	for _, m := range machines {
		p := Place{Name: m.Name, On: m.Online(now) && !m.Updating, Updating: m.UpdatingNow(now), Slots: m.Slots, Running: running[m.Name], AnyToo: true}
		stays, _, err := s.Flag(StaysWorker(m.Name))
		if err != nil {
			return nil, err
		}
		p.Stays = stays != ""
		old, _, err := s.Flag(NoReviewsWorker(m.Name))
		if err != nil {
			return nil, err
		}
		p.NoReviews = old != ""
		if _, p.Paused, err = s.MachinePaused(m.Name, now); err != nil {
			return nil, err
		}
		_, none := rooms[m.Name]
		p.NoRoom = none && m.Online(now)
		p.On = p.On && !p.Paused && !p.NoRoom
		out = append(out, p)
	}
	server := Place{Name: ServerMachine, On: true, Running: running[""]}
	if n, _, err := s.Flag(serverSlots); err != nil {
		return nil, err
	} else if n != "" {
		server.Slots, _ = strconv.Atoi(n)
	}
	if held, _, _, err := s.ServerHeld(); err != nil {
		return nil, err
	} else if held {
		server.On, server.Updating = false, true
	}
	if _, none := rooms[ServerMachine]; none {
		server.On, server.NoRoom = false, true
	}
	out = append(out, server)
	for i := range out {
		every := set[out[i].Name].repos == everyRepo
		if x, ok := set[out[i].Name]; ok && x.repos != "" && !every {
			out[i].Repos = []string{}
			_ = json.Unmarshal([]byte(x.repos), &out[i].Repos)
		}
		if out[i].Name == ServerMachine {
			out[i].AnyToo = every || out[i].Repos != nil || len(machines) == 0
		}
	}
	slices.SortStableFunc(out, func(a, b Place) int {
		pa, pb := set[a.Name].position, set[b.Name].position
		switch {
		case pa > 0 && pb > 0:
			return cmp.Compare(pa, pb)
		case pa > 0:
			return -1
		case pb > 0:
			return 1
		}
		return 0
	})
	return out, nil
}

// SetMachineRepos keeps the repositories whose tasks the computer called name, or kamar's server, takes, by their
// sources; nil takes every one.
func (s *Store) SetMachineRepos(name string, sources []string) error {
	data := ""
	if sources != nil {
		b, err := json.Marshal(sources)
		if err != nil {
			return err
		}
		data = string(b)
	}
	_, err := s.db.Exec(`INSERT INTO machine_places (name, repos) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET repos = excluded.repos`, name, data)
	return err
}

// everyRepo is what machine_places keeps for kamar's server to take the tasks of any computer of every repository, also
// of those the user adds later; with nothing there, it takes its own of every one and none of any computer.
const everyRepo = "*"

// SetServerTakesAny has kamar's server take the tasks of any computer, as well as its own, of every repository.
func (s *Store) SetServerTakesAny() error {
	_, err := s.db.Exec(`INSERT INTO machine_places (name, repos) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET repos = excluded.repos`, ServerMachine, everyRepo)
	return err
}

// SetMachineOrder keeps the order in which the computers take the tasks any of them may run, kamar's server among them
// as ServerMachine; one it does not name goes after.
func (s *Store) SetMachineOrder(names []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE machine_places SET position = 0`); err != nil {
		return err
	}
	for i, name := range names {
		if _, err := tx.Exec(`INSERT INTO machine_places (name, position) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET position = excluded.position`,
			name, i+1); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ErrNotTaken marks a computer that does not take the tasks of a repository.
var ErrNotTaken = errors.New("does not take the tasks of this repository")

// TakenBy says which repositories, by source, the computer called name, or kamar's server as ServerMachine, takes the
// tasks of: every one for a computer kamar does not know yet.
func (s *Store) TakenBy(name string) (func(source string) bool, error) {
	places, err := s.Places(time.Now())
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(places, func(p Place) bool { return p.Name == name }); i >= 0 {
		return places[i].Takes, nil
	}
	return Place{}.Takes, nil
}

// CheckTakes says why machine, as a task keeps it, cannot run the tasks of the repository at source, if it cannot.
func (s *Store) CheckTakes(machine, source string) error {
	if machine == AnyMachine {
		return nil
	}
	takes, err := s.TakenBy(MachineKey(machine))
	if err != nil || takes(source) {
		return err
	}
	return fmt.Errorf("%s %w, as Settings say: pick another computer, or \"any\"", cmp.Or(machine, "kamar's server"), ErrNotTaken)
}

// HomeOf is where a new task of the repository at source goes when nobody says: machine, or any computer when that one
// does not take the repository.
func (s *Store) HomeOf(machine, source string) string {
	if errors.Is(s.CheckTakes(machine, source), ErrNotTaken) {
		return AnyMachine
	}
	return machine
}

// PlaceFor is where a task of the repository at source goes: machine, which has to take the repository when someone
// chose it for the task, and gives way to any computer when only kamar's settings did.
func (s *Store) PlaceFor(machine string, chosen bool, source string) (string, error) {
	if chosen {
		return machine, s.CheckTakes(machine, source)
	}
	return s.HomeOf(machine, source), nil
}

// nextFor returns the queued task that runs next on machine, as MachineKey names it, besides those of busy: the oldest
// of its own and of those any computer may run that no free computer before it in the order takes, all of repositories
// it takes.
func (s *Store) nextFor(machine string, busy []string) (id, queuedOn string, ok bool, err error) {
	type queued struct {
		id, source, machine, ranOn string
		anew, reviews              bool
	}
	own := machineOfKey(machine)
	tasks, err := many(s.read, `SELECT id, source, machine, ran_on, CASE WHEN json_valid(report) THEN json_extract(report, '$.NewAgent') END IS NOT NULL, EXISTS (SELECT 1 FROM pull_reviews WHERE task = tasks.id)
		FROM tasks WHERE state = ? AND machine IN (?, ?)
		ORDER BY schedule = '' AND guard = '', created_at, rowid`, func(row scanner) (queued, error) {
		var q queued
		return q, row.Scan(&q.id, &q.source, &q.machine, &q.ranOn, &q.anew, &q.reviews)
	}, Queued, own, AnyMachine)
	if err != nil || len(tasks) == 0 {
		return "", "", false, err
	}
	places, err := s.Places(time.Now())
	if err != nil {
		return "", "", false, err
	}
	at := slices.IndexFunc(places, func(p Place) bool { return p.Name == machine })
	if at >= 0 && (places[at].Paused || places[at].NoRoom) {
		return "", "", false, nil
	}
	for _, q := range tasks {
		if slices.Contains(busy, q.id) {
			continue
		}
		follows := func(p Place) bool { return p.Follows(q.ranOn, q.anew) && !(q.reviews && p.NoReviews) }
		if at >= 0 && (!places[at].Takes(q.source) || !follows(places[at])) {
			continue
		}
		if q.machine == AnyMachine {
			if at < 0 || places[at].full() || !places[at].TakesAny(q.source) ||
				slices.ContainsFunc(places[:at], func(p Place) bool { return p.Free() && p.TakesAny(q.source) && follows(p) }) {
				continue
			}
		}
		return q.id, q.machine, true, nil
	}
	return "", "", false, nil
}

// claim marks running on machine, as MachineKey names it, the task that runs next there, by the device worker or, with
// none, by the process pid, or reports there is none. With hand, it keeps how the task was, as HandFor says.
func (s *Store) claim(machine, worker string, pid int, busy []string, hand bool) (Task, bool, error) {
	handed := `handed = ''`
	if hand {
		handed = handing
	}
	for {
		id, on, ok, err := s.nextFor(machine, busy)
		if err != nil || !ok {
			return Task{}, false, err
		}
		now := stamp(time.Now())
		lease := ""
		if worker != "" {
			lease = now
		}
		// The computer its agent worked on answers again only when that is the one that takes it: on another, a new agent
		// starts.
		t, err := scan(s.db.QueryRow(`UPDATE tasks SET state = ?, started_at = ?, pid = ?, worker = ?, lease = ?, machine = ?,
			reply = CASE WHEN substr(reply, 1, ?) = ? AND ran_on NOT IN ('', ?) THEN ? || substr(reply, ?) ELSE reply END,
			ran_on = CASE WHEN ran_on = '' THEN ? ELSE ran_on END, `+firstStart+`, `+handed+` WHERE id = ? AND state = ? AND machine = ? RETURNING `+columns,
			Running, now, pid, worker, lease, machineOfKey(machine), len(ComputerBack), ComputerBack, machine, MovedOn, len(ComputerBack)+1,
			machine, now, id, Queued, on))
		if errors.Is(err, sql.ErrNoRows) {
			// Another computer took it, or the user moved it, in between.
			continue
		}
		return t, err == nil, err
	}
}

// QueuedForAny are the queued tasks any computer may run, in the order they run.
func (s *Store) QueuedForAny() ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? AND machine = ? ORDER BY schedule = '' AND guard = '', created_at, rowid`,
		scanLine, Queued, AnyMachine)
}

// MovedOn starts what kamar tells the agent of a task the user moved to another computer while it ran.
const MovedOn = "Kamar: the user moved this task to another computer while you worked, which stopped you. Go on with the task there, " +
	"and end as you were asked to."

// ChangeMachine has a task run on machine, which AnyMachine may be, from now on. One in the backlog or the queue just
// waits there. One that runs is stopped, which stopping reports, and goes back to the queue there once it has; for any
// computer it runs on where it is, and only its next round may run elsewhere. One that ended or waits keeps the
// computer that has its worktree until it goes on, which it does there.
func (s *Store) ChangeMachine(id, machine string) (stopping bool, err error) {
	return s.changeMachine(id, machine, true)
}

// ChangeMachineOfIdle is ChangeMachine for who was not told that it stops the task's agent: it fails with ErrBusy when
// it would, as when the task started meanwhile.
func (s *Store) ChangeMachineOfIdle(id, machine string) error {
	_, err := s.changeMachine(id, machine, false)
	return err
}

func (s *Store) changeMachine(id, machine string, stop bool) (stopping bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var state State
	var source, now, asked string
	var moving bool
	err = tx.QueryRow(`SELECT state, source, machine, stop_asked, moving FROM tasks WHERE id = ?`, id).Scan(&state, &source, &now, &asked, &moving)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, fmt.Errorf("%w: %s", ErrNotFound, id)
	case err != nil:
		return false, err
	}
	at := stamp(time.Now())
	next := MachineKey(machine)
	switch state {
	case Backlog, Queued:
		// One that waited for its computer to answer again, or to be resumed, no longer does.
		_, err = tx.Exec(`UPDATE tasks SET machine = ?, placed = 1, next_machine = '', moved_at = ?,
			reply = CASE WHEN ran_on = ? THEN reply WHEN substr(reply, 1, ?) = ? THEN ? || substr(reply, ?)
				WHEN substr(reply, 1, ?) = ? THEN ? || substr(reply, ?) ELSE reply END WHERE id = ?`,
			machine, at, next, len(ComputerBack), ComputerBack, MovedOn, len(ComputerBack)+1, len(PausedBack), PausedBack, MovedOn, len(PausedBack)+1, id)
	case Running:
		switch {
		case asked != "" && !moving:
			return false, fmt.Errorf("%w: task %s is stopping", ErrBusy, id)
		case machine == now && !moving:
			_, err = tx.Exec(`UPDATE tasks SET next_machine = '', moved_at = ? WHERE id = ?`, at, id)
		case machine == AnyMachine && !moving:
			_, err = tx.Exec(`UPDATE tasks SET next_machine = ?, placed = 1, moved_at = ? WHERE id = ?`, next, at, id)
		case !stop && !moving:
			return false, fmt.Errorf("%w: task %s runs now, and this stops it: change it again if that is what you want", ErrBusy, id)
		default:
			stopping = true
			_, err = tx.Exec(`UPDATE tasks SET next_machine = ?, placed = 1, moving = 1, stop_asked = ?, moved_at = ? WHERE id = ?`, next, at, at, id)
		}
	default:
		if machine == now {
			next = ""
		}
		_, err = tx.Exec(`UPDATE tasks SET next_machine = ?, placed = 1, moved_at = ? WHERE id = ?`, next, at, id)
	}
	if err != nil {
		return false, err
	}
	return stopping, tx.Commit()
}

// toNext has a task that goes on run on the computer it was moved to, if it was.
const toNext = `machine = CASE next_machine WHEN '' THEN machine WHEN 'server' THEN '' ELSE next_machine END, next_machine = ''`

// keepsWorktree has a task that stops being queued or running belong again to the computer that has its worktree, and
// its next round to the one it was to run on, when a move to it never got to work.
const keepsWorktree = `next_machine = CASE WHEN ran_on = '' OR next_machine != '' OR ran_on = CASE machine WHEN '' THEN 'server' ELSE machine END THEN next_machine
		WHEN machine = '' THEN 'server' ELSE machine END,
	machine = CASE ran_on WHEN '' THEN machine WHEN 'server' THEN '' ELSE ran_on END, moving = 0`

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

// keepPlace reads in a run's report the computer that has the task's worktree and keeps it. The worktree a computer
// before it made is left for that computer to remove when the task's work is in or dropped.
func keepPlace(db execer, id string, report json.RawMessage) error {
	var r struct{ Machine string }
	if json.Unmarshal(report, &r) != nil || r.Machine == "" {
		return nil
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO task_leftovers (task, machine) SELECT id, ran_on FROM tasks WHERE id = ? AND ran_on != '' AND ran_on != ?`,
		id, r.Machine); err != nil {
		return err
	}
	if _, err := db.Exec(`DELETE FROM task_leftovers WHERE task = ? AND machine = ?`, id, r.Machine); err != nil {
		return err
	}
	_, err := db.Exec(`UPDATE tasks SET ran_on = ? WHERE id = ? AND ran_on != ?`, r.Machine, id, r.Machine)
	return err
}

// requeueMoved queues a running task that stopped for the user to move it, on the computer they moved it to, with
// report, or the one it had when that one has fewer rounds, and reports whether it was so.
func requeueMoved(db execer, id string, report json.RawMessage) (bool, error) {
	var had, reply string
	err := db.QueryRow(`SELECT report, reply FROM tasks WHERE id = ? AND state = ? AND moving = 1`, id, Running).Scan(&had, &reply)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rounds := func(data string) int {
		var r struct{ Rounds []json.RawMessage }
		if data == "" || json.Unmarshal([]byte(data), &r) != nil {
			return -1
		}
		return len(r.Rounds)
	}
	keep := had
	if rounds(string(report)) >= rounds(had) && rounds(string(report)) >= 0 {
		keep = string(report)
	}
	switch {
	case rounds(keep) < 0:
		// It never got to work: it starts there as a new task would.
		keep, reply = "", ""
	case strings.HasPrefix(reply, MovedOn):
	case strings.HasPrefix(reply, ComputerBack):
		// What kamar kept of what it was told before goes on with it.
		reply = MovedOn + strings.TrimPrefix(reply, ComputerBack)
	case strings.HasPrefix(reply, PausedBack):
		reply = MovedOn + strings.TrimPrefix(reply, PausedBack)
	case reply != "":
		reply = MovedOn + toldBefore + reply
	default:
		reply = MovedOn
	}
	now := stamp(time.Now())
	if _, err := db.Exec(`UPDATE tasks SET state = ?, report = ?, reply = ?, error = '', stop_asked = '', stopped = '', finished_at = '', lease = '', handed = '', pid = 0, moving = 0,
		moved_at = ?, `+worked+`, `+toNext+` WHERE id = ?`, Queued, keep, reply, now, now, id); err != nil {
		return false, err
	}
	_, err = db.Exec(`DELETE FROM live_changes WHERE task = ?`, id)
	return err == nil, err
}
