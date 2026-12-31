// Package store keeps kamar's tasks and what came of them in one SQLite file, written only by kamar.
package store

import (
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/reason"
)

// State is where a task stands.
type State string

const (
	// Backlog is a task nobody has started yet: it waits for the user to start it, and no agent takes it till then.
	Backlog    State = "backlog"
	Queued     State = "queued"
	Running    State = "running"
	Done       State = "done"
	NotDone    State = "not_done"
	NeedsHuman State = "needs_human"
	// Waiting is a task whose agent asked the user something: it goes on, queued again, once the user answers.
	Waiting   State = "waiting"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// Task is one piece of work and what came of it: Issue is the Linear issue it comes from, if any, Proposal the
// proposal of Strange's it was approved from, if any, Report the factory's report once it ran, as JSON, and StopAsked
// when someone asked to stop it while it ran. A task of a list has no Report, which may take megabytes, but its Outline.
type Task struct {
	ID     string
	Issue  string
	Source string
	Base   string
	Text   string
	// Gates are the checks its changes pass: the ones it was given by hand, when OwnGates says so, or else its
	// repository's as it was made, which stand only for a repository kamar.yaml no longer has: see GatesNow.
	Gates    []gates.Gate
	OwnGates bool `json:",omitempty"`
	WantsPR  bool
	State    State
	Report   json.RawMessage
	// Outline is, on a task of a list, its report with only what lists show of it, in the same shape; Get gives the
	// whole report.
	Outline   json.RawMessage `json:"-"`
	PRNumber  int
	PRURL     string
	Error     string
	Created   time.Time
	Started   time.Time
	Finished  time.Time
	StopAsked time.Time
	Proposal  string
	// Machine is where the task runs: on kamar's server when empty, on the user's computer of that name, or, when it is
	// AnyMachine, on the first of them that can take it.
	Machine string
	// Placed says someone, or kamar's settings when it was made, chose Machine: an empty one is then kamar's server, and
	// not a task that never had a computer.
	Placed bool `json:",omitempty"`
	// Next is where its next round runs once the user moved it there, as MachineKey names it, and Moving says it is
	// being stopped to run there.
	Next   string `json:",omitempty"`
	Moving bool   `json:",omitempty"`
	// RanOn is the computer that has its worktree, as MachineKey names it; empty before it ran.
	RanOn string `json:",omitempty"`
	// Worker is the paired device that runs it on a computer, and Lease when that device last said it still does.
	Worker string
	Lease  time.Time
	// Handed says that device was handed the task and has said nothing of it yet, as when it never got the answer.
	Handed bool `json:"-"`
	// Reply is what the user said for a task that ended short to go on with, until it runs again.
	Reply string `json:",omitempty"`
	// Publishing says its pull request waits to be opened by the computer that ran it, which has its worktree.
	Publishing bool `json:",omitempty"`
	// FirstStarted is when it first ran, which Started no longer says once it went on, and Worked how long its runs
	// took together, as far as the store saw them end.
	FirstStarted time.Time     `json:",omitzero"`
	Worked       time.Duration `json:",omitempty"`
	// Plan says a planner makes the task ready for an agent from its issue before its first round.
	Plan bool `json:",omitempty"`
	// IssueRead is the issue as kamar read it when it took the task, which tells whether the user edited the task since.
	IssueRead string `json:",omitempty"`
	// Stopped is who stopped the task, or left it short, when and why, until it goes on; nil for one stopped before
	// kamar kept it.
	Stopped *Stop `json:",omitempty"`
	// Start is how a task of the backlog starts: when the user starts it, or on its own once After, the tasks it goes
	// after, are in; Position is its place in the backlog, and Demoted why it went back to manual, when it did.
	Start    Start     `json:",omitempty"`
	After    []string  `json:",omitempty"`
	Position int       `json:",omitempty"`
	Demoted  *Demotion `json:",omitempty"`
	// Schedule is the scheduled task that made it, if one did; it goes ahead of the rest in the backlog and the queue.
	Schedule string `json:",omitempty"`
	// Guard is the guard that made it as something happened, if one did; it goes ahead of the rest as Schedule does.
	Guard string `json:",omitempty"`
	// ReportOnly says the task ends with its agent's report instead of a change: it has no gates and no pull request,
	// and what its agent changes in the repository stays unpublished.
	ReportOnly bool `json:",omitempty"`
	// Investigates is the issue of an error tracker the task looks into, for a task that ends with its report on it:
	// what the user decides of the report, kamar does on that issue.
	Investigates *TrackedError `json:",omitempty"`
	// Chat is the conversation of kamar's app that asked for it, if one did, from when the app had them.
	Chat string `json:",omitempty"`
	// OwnIssue is the issue of kamar's own the task carries out, by its reference. It is not in Issue, which is Linear's
	// or GitHub's: both may look the same, and nothing outside kamar knows this one.
	OwnIssue string `json:",omitempty"`
	// Files are the captures its agent gets.
	Files []Capture `json:",omitempty"`
	// Reviews is the pull request the task reviews, as owner/name#number, for one that ends with that review: it leaves
	// the tasks as it ends, and its PullReview keeps what came of it.
	Reviews string `json:",omitempty"`
}

// IssueRef is the issue the task comes from, wherever it is kept, as the apps name it.
func (t Task) IssueRef() string {
	if t.OwnIssue != "" {
		return t.OwnIssue
	}
	return t.Issue
}

// The sources of an issue: kamar itself, GitHub and Linear.
const (
	KindOwn    = "kamar"
	KindGitHub = "github"
	KindLinear = "linear"
)

// IssueKind is the source of the task's issue, or none without one.
func (t Task) IssueKind() string {
	switch {
	case t.OwnIssue != "":
		return KindOwn
	case strings.Contains(t.Issue, "#"):
		return KindGitHub
	case t.Issue != "":
		return KindLinear
	}
	return ""
}

// Again is a new task of the backlog that asks what t asks: on its repository, where t runs next, or on any computer
// when that one no longer takes the repository. What a task asks is copied here alone; how t went, and who made it,
// stay with t.
func (s *Store) Again(t Task) Task {
	return Task{Issue: t.Issue, Source: t.Source, Base: t.Base, Text: t.Text, Gates: t.Gates, OwnGates: t.OwnGates, WantsPR: t.WantsPR, State: Backlog,
		Machine: s.HomeOf(t.NextMachine(), t.Source), Placed: t.Placed, ReportOnly: t.ReportOnly, Investigates: t.Investigates,
		OwnIssue: t.OwnIssue, Files: t.Files}
}

// Outlined is what lists show of its report: the Outline of a task of a list, or the whole Report of one that Get gave.
func (t Task) Outlined() json.RawMessage {
	if len(t.Outline) > 0 {
		return t.Outline
	}
	return t.Report
}

// GatesNow are the gates the task passes now: its own, when it was given them by hand, or else those repo says its
// repository has now, or the ones it was made with when repo knows no such repository.
func (t Task) GatesNow(repo func(source string) ([]gates.Gate, bool)) []gates.Gate {
	if t.OwnGates || t.ReportOnly || repo == nil {
		return t.Gates
	}
	if gs, ok := repo(t.Source); ok {
		return gs
	}
	return t.Gates
}

// Moved says whether the task goes on on another computer than the one that has its worktree.
func (t Task) Moved() bool { return t.RanOn != "" && t.RanOn != MachineKey(t.Machine) }

// NextMachine is where the task runs next, as its Machine says it: the computer the user moved its next round to, or the
// one it has.
func (t Task) NextMachine() string {
	if t.Next != "" {
		return machineOfKey(t.Next)
	}
	return t.Machine
}

// TrackedError is an issue of an error tracker of kamar.yaml: the tracker's name there and the kind of API it answers
// with, the issue's id and link, its title, and the issue of Linear linked to it in the tracker, if one is.
type TrackedError struct {
	Tracker   string `json:"tracker"`
	Kind      string `json:"kind,omitempty"`
	ID        string `json:"id"`
	URL       string `json:"url,omitempty"`
	Title     string `json:"title,omitempty"`
	Linear    string `json:"linear,omitempty"`
	LinearURL string `json:"linear_url,omitempty"`
	// Also are the other issues of the same incident the task looks into with it, on which kamar does the same.
	Also []TrackedError `json:"also,omitempty"`
}

// Each is the issue and the others of its incident, the first first.
func (e TrackedError) Each() []TrackedError {
	first := e
	first.Also = nil
	return append([]TrackedError{first}, e.Also...)
}

// ErrNotFound marks a task the store does not have.
var ErrNotFound = errors.New("no such task")

// readers is how many reads go at once: enough that a long one holds nobody up, and few enough that their caches stay
// small.
const readers = 16

// Store is the database: db is the one connection that writes, and read those that only read, which wait neither for
// each other nor for a write, nor make one wait.
type Store struct {
	db, read *sql.DB
	// folder is the one the database is in.
	folder string
	// firing keeps two runs of a scheduled task from making a task each at once.
	firing sync.Mutex
	// unkept is what SetRoom could not keep in the database, by the computer's name, nil for one with room again.
	unkept map[string]*NoRoom
	room   sync.Mutex
	// Writes, when set as kamar starts, is how it writes to the user, read each time, for the questions the store asks.
	Writes func() Writing
}

// DB is the database itself, for what keeps tables of its own in it, such as the vault of secrets.
func (s *Store) DB() *sql.DB { return s.db }

// Folder is kamar's data folder, where the database is.
func (s *Store) Folder() string { return s.folder }

// migrations are the steps that make the database, one file each in migrations/, applied in the order of their names.
// A new step is a new file named <YYYYMMDDhhmm>-<what>.sql, the time it was written, whatever the last one is. A
// published step is never edited, as databases that ran it would not run it again: what changes goes in a new file,
// which TestPublishedMigrationsAreNotEdited enforces.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

var migrations = mustLoadMigrations(migrationFiles)

// Open opens the database at path, making it and its folder the first time.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := keepMissingCosts(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: keeping what the tasks cost and measure: %w", path, err)
	}
	read, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		db.Close()
		return nil, err
	}
	read.SetMaxOpenConns(readers)
	read.SetMaxIdleConns(4)
	return &Store{db: db, read: read, folder: filepath.Dir(path)}, nil
}

func (s *Store) Close() error { return errors.Join(s.read.Close(), s.db.Close()) }

// Add queues a task and returns it with its new id. One of an issue of kamar's own that another task goes on with is made
// without it.
func (s *Store) Add(t Task) (Task, error) {
	its := true
	added, err := s.insert(t, func(tx *sql.Tx, id string) (err error) {
		if t.OwnIssue == "" {
			return nil
		}
		if its, err = takeOver(tx, t.OwnIssue, id); err != nil || its {
			return err
		}
		_, err = tx.Exec(`UPDATE tasks SET own_issue = '' WHERE id = ?`, id)
		return err
	})
	if !its {
		added.OwnIssue = ""
	}
	return added, err
}

// firstPlace is the place ahead of every task and every issue of kamar's own, which are in one order.
const firstPlace = `(SELECT min(coalesce((SELECT min(position) FROM tasks), 1), coalesce((SELECT min(position) FROM own_issues), 1)) - 1)`

// insert keeps a new task, along with what with does once it is in.
func (s *Store) insert(t Task, with func(tx *sql.Tx, id string) error) (Task, error) {
	g, err := json.Marshal(nonNil(t.Gates))
	if err != nil {
		return t, err
	}
	if t.State != Backlog {
		t.State = Queued
	}
	// One that waits for the user's OK waits for it in the backlog, whatever state it was asked for.
	if t.Start == Ask {
		t.State = Backlog
	}
	if t.Start != Auto && t.Start != Ask {
		t.Start = Manual
	}
	after, err := s.checkAfter("", t.After)
	if err != nil {
		return t, err
	}
	t.After = after
	t.Placed = t.Placed || t.Machine != ""
	t.Created = time.Now().UTC().Truncate(time.Second)
	// The issues of kamar's own are in the same order.
	place := `(SELECT max(coalesce((SELECT max(position) FROM tasks), 0), coalesce((SELECT max(position) FROM own_issues), 0)) + 1)`
	if t.Schedule != "" || t.Guard != "" {
		place = firstPlace
	}
	tx, err := s.db.Begin()
	if err != nil {
		return t, err
	}
	defer tx.Rollback()
	for range 5 {
		t.ID = newID()
		err = tx.QueryRow(`INSERT INTO tasks (id, issue, source, base, text, gates, wants_pr, state, created_at, proposal, machine, plan, issue_read, start_mode, after_tasks, schedule, guard, report_only, investigates, chat, placed, own_gates, own_issue, files, position)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, `+place+`) RETURNING position`,
			t.ID, t.Issue, t.Source, t.Base, t.Text, string(g), t.WantsPR, t.State, stamp(t.Created), t.Proposal, t.Machine, t.Plan, t.IssueRead,
			t.Start, idList(t.After), t.Schedule, t.Guard, t.ReportOnly, trackedJSON(t.Investigates), t.Chat, t.Placed, t.OwnGates,
			t.OwnIssue, asJSON(t.Files)).Scan(&t.Position)
		if err == nil || !isUnique(err) {
			break
		}
	}
	if err != nil {
		return t, err
	}
	if err := with(tx, t.ID); err != nil {
		return t, err
	}
	return t, tx.Commit()
}

// Claim takes the oldest queued task that runs on kamar's server and marks it running in this process, or reports
// there is none.
func (s *Store) Claim() (Task, bool, error) {
	return s.claim(ServerMachine, "", os.Getpid(), nil, false)
}

// ClaimFor takes the oldest queued task that runs on the computer called machine, or that any may run when it is its
// turn, and marks it running there, by the paired device worker, or reports there is none. A task of still, which the
// worker still runs, as when kamar queued it again after its computer stopped answering, waits for that run to end, so
// that its end is not taken for the new run's.
func (s *Store) ClaimFor(machine, worker string, still ...string) (Task, bool, error) {
	return s.claim(machine, worker, 0, still, false)
}

// Renew records that the device worker still runs the tasks of ids, and returns those of them it no longer has to:
// the ones that ended, someone asked to stop, or another device runs. One kamar queued to start anew as the worker's
// computer stopped answering runs on. The worker has got those it was handed that it runs.
func (s *Store) Renew(worker string, ids []string) (stop []string, err error) {
	now := stamp(time.Now())
	for _, id := range ids {
		res, err := s.db.Exec(`UPDATE tasks SET lease = ?, handed = '' WHERE id = ? AND worker = ? AND state = ?`, now, id, worker, Running)
		n, err := rows(res, err)
		if err != nil {
			return nil, err
		}
		runs := n > 0
		if !runs {
			if runs, err = s.StillRuns(id, worker); err != nil {
				return nil, err
			}
		}
		asked, _ := s.StopAsked(id)
		if !runs || asked {
			stop = append(stop, id)
		}
	}
	return stop, nil
}

// Lapse takes back the tasks running on a computer that has not said it still runs them for longer than after, as
// when it was turned off, and returns how many. Each goes back to the queue on that computer, to go on in its session
// when it answers again, or to start anew when its agent had not started, or waits for a person with a decision, as
// cutRun says, saying which computer it was and since when it said nothing; one somebody had asked to stop ends
// cancelled as they asked, saying why it ended then. One its computer was handed and never said it got goes back to
// the queue as it was, as it never ran.
func (s *Store) Lapse(after time.Duration) (int, error) {
	before := stamp(time.Now().Add(-after))
	n, err := s.lapseHanded(before)
	if err != nil {
		return n, err
	}
	type lapsed struct {
		id, machine, lease string
		moving             bool
	}
	gone, err := many(s.read, `SELECT id, machine, lease, moving FROM tasks WHERE state = ? AND worker != '' AND lease < ?`,
		func(row scanner) (lapsed, error) {
			var l lapsed
			return l, row.Scan(&l.id, &l.machine, &l.lease, &l.moving)
		}, Running, before)
	if err != nil {
		return n, err
	}
	for _, l := range gone {
		if l.moving {
			if ok, err := requeueMoved(s.db, l.id, nil); err != nil {
				return n, err
			} else if ok {
				n++
			}
			continue
		}
		if ok, err := requeuePaused(s.db, l.id, nil); err != nil {
			return n, err
		} else if ok {
			n++
			continue
		}
		why := reason.ComputerGoneSince.Text("name", l.machine, "at", l.lease)
		if ok, err := s.cut(l.id, nil, why, `lease < ? AND stop_asked = ''`, before); err != nil {
			return n, err
		} else if ok {
			n++
			continue
		}
		// Someone asked to stop it, and its computer went quiet before it said it had: it ends as they asked, stopped by
		// them, as it would have once its computer said so.
		now := stamp(time.Now())
		res, err := s.db.Exec(`UPDATE tasks SET state = ?, error = ?, finished_at = ?, `+worked+`,
			stopped = CASE WHEN stopped != '' THEN stopped ELSE `+kamarStop+` END,
			report = CASE WHEN json_valid(report) THEN json_remove(report, '$.`+wentOn+`') ELSE report END, `+keepsWorktree+`
			WHERE id = ? AND state = ? AND worker != '' AND lease < ? AND stop_asked != ''`,
			Cancelled, why, now, now, PartWorker, now, why, l.id, Running, before)
		k, err := rows(res, err)
		if err != nil {
			return n, err
		}
		n += int(k)
		if err := keepCost(s.db, l.id); err != nil {
			return n, err
		}
	}
	return n, settleReviews(s.db)
}

// cut is cutRun in a transaction of its own.
func (s *Store) cut(id string, report json.RawMessage, why, still string, args ...any) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	ok, err := s.cutRun(tx, id, report, why, still, args...)
	if err != nil || !ok {
		return false, err
	}
	return true, tx.Commit()
}

// Mine reports whether a running task is run by the device worker, so that only that device records how it goes.
func (s *Store) Mine(id, worker string) bool {
	var n int
	err := s.read.QueryRow(`SELECT count(*) FROM tasks WHERE id = ? AND worker = ? AND state = ?`, id, worker, Running).Scan(&n)
	return err == nil && n == 1
}

// Begin starts a task of the backlog: it queues it to run where machine says, kamar's server when empty.
func (s *Store) Begin(id, machine string) error {
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, machine = ?, placed = 1 WHERE id = ? AND state = ?`, Queued, machine, id, Backlog)
	if n, err := rows(res, err); err != nil || n > 0 {
		return err
	}
	var state State
	err = s.read.QueryRow(`SELECT state FROM tasks WHERE id = ?`, id).Scan(&state)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	case err != nil:
		return err
	}
	return fmt.Errorf("task %s is %s already, not in the backlog", id, strings.ReplaceAll(string(state), "_", " "))
}

// Start marks a queued task running in this process, for one run at once by hand instead of from the queue.
func (s *Store) Start(id string) error {
	now := stamp(time.Now())
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, started_at = ?, pid = ?, handed = '', `+firstStart+` WHERE id = ? AND state = ?`,
		Running, now, os.Getpid(), now, id, Queued)
	return affected(res, err, fmt.Errorf("task %s is not queued", id))
}

// Finish records how a running task ended and its report.
// One that was stopped for the user to move it goes back to the queue on the computer they moved it to instead, one
// stopped for the pause of its computer to the queue there, as requeuePaused says, and
// one that ended because kamar worker was stopped while it ran it, as when its computer shut down, goes on there by
// itself once that computer is back, or waits for a person, as cutRun says.
func (s *Store) Finish(id string, state State, report json.RawMessage, failure string) error {
	if err := s.noteLeaks(id, report); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := keepPlace(tx, id, report); err != nil {
		return err
	}
	if state == Cancelled {
		if ok, err := requeueMoved(tx, id, report); err != nil {
			return err
		} else if ok {
			return tx.Commit()
		}
		if !reason.Is(failure, reason.WorkerStoppedByHand) {
			if ok, err := requeuePaused(tx, id, report); err != nil {
				return err
			} else if ok {
				return tx.Commit()
			}
		}
	}
	if state == Cancelled && reason.Is(failure, reason.WorkerStopped) {
		// kamar worker was stopped while it ran the task, not by a person: the computer goes on with it once it is back.
		if ok, err := s.cutRun(tx, id, report, failure, `stop_asked = '' AND moving = 0`); err != nil {
			return err
		} else if ok {
			return tx.Commit()
		}
	}
	now := stamp(time.Now())
	why := failure
	if why == "" {
		var r struct{ Why string }
		_ = json.Unmarshal(report, &r)
		why = r.Why
	}
	// A task that ends short keeps who stopped it: a person who asked to stop it, when it ended cancelled for that, or
	// kamar's stop while its reason holds; otherwise kamar on its own, now, as when publishing it failed after it
	// stopped. One that is done or waits for an answer is not stopped.
	short := state == Cancelled || state == NotDone || state == NeedsHuman || state == Failed
	_, err = tx.Exec(`UPDATE tasks SET state = ?, report = ?, error = ?, finished_at = ?, reply = '', `+keepsWorktree+`,
		stopped = CASE WHEN NOT ? THEN ''
			WHEN stopped != '' AND json_extract(stopped, '$.by') != 'kamar' AND ? THEN stopped
			WHEN stopped != '' AND json_extract(stopped, '$.by') = 'kamar' AND (? = '' OR json_extract(stopped, '$.reason') = ?) THEN stopped
			ELSE `+kamarStop+` END,
		`+worked+` WHERE id = ?`,
		state, string(report), failure, now, short, state == Cancelled, why, why, partOf(why), now, why, now, id)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM live_changes WHERE task = ?`, id); err != nil {
		return err
	}
	if state == Cancelled && reason.Is(failure, reason.WorkerStoppedByHand) {
		// A person stopped kamar worker and the task with it: it keeps that, not a stop of kamar's own.
		if _, err := tx.Exec(`UPDATE tasks SET stopped = json_object('by', ?, 'machine', machine, 'at', ?, 'reason', ?)
			WHERE id = ? AND json_extract(stopped, '$.by') = ?`, StopByCLI, now, failure, id, StopByKamar); err != nil {
			return err
		}
	}
	if err := leasePublish(tx, id, state, why); err != nil {
		return err
	}
	if err := keepCost(tx, id); err != nil {
		return err
	}
	if err := settleReviews(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// leasePublish has a task that ended state, for why, and that the computer that ran it publishes now, as a run that
// ends done does on its own, handed to that computer to publish again once PublishLease is over without it saying it
// opened its pull request, as when it went off meanwhile; one whose publishing failed is not, as that says.
func leasePublish(tx execer, id string, state State, why string) error {
	if partOf(why) == PartPublish {
		_, err := tx.Exec(`UPDATE tasks SET publish = '' WHERE id = ?`, id)
		return err
	}
	if state != Done && state != NeedsHuman {
		return nil
	}
	_, err := tx.Exec(`UPDATE tasks SET publish = ? WHERE id = ? AND wants_pr AND pr_url = '' AND machine != '' AND NOT report_only AND publish = ''
		AND (state = ? OR CASE WHEN json_valid(report) THEN COALESCE(json_array_length(report, '$.Commits'), 0) ELSE 0 END > 0)`,
		stamp(time.Now().Add(PublishLease)), id, Done)
	return err
}

// firstStart keeps when a task first ran, from the time its one argument gives, as it starts, and worked adds how long the run that ends took to the task's
// time at work, from the time its one argument gives; only a running task's run counts.
const (
	firstStart = `first_started_at = CASE WHEN first_started_at = '' THEN ? ELSE first_started_at END`
	worked     = `worked = worked + CASE WHEN state = 'running' AND started_at != ''
		THEN max(0, CAST(round((julianday(?) - julianday(started_at)) * 86400) AS INTEGER)) ELSE 0 END`
)

// Progress keeps the report so far of a task while it runs, which stays as its report if the run dies.
func (s *Store) Progress(id string, report json.RawMessage) error {
	if err := s.noteLeaks(id, report); err != nil {
		return err
	}
	if err := keepPlace(s.db, id, report); err != nil {
		return err
	}
	// The run kamar had go on after its computer stopped keeps the mark that says so, for as long as it runs.
	r := string(report)
	res, err := s.db.Exec(`UPDATE tasks SET report = CASE WHEN NOT json_valid(report) OR NOT json_valid(?) THEN ?
			WHEN json_type(report, '$.`+wentOn+`') IS NULL THEN ? ELSE json_set(?, '$.`+wentOn+`', json_extract(report, '$.`+wentOn+`')) END
		WHERE id = ? AND state = ?`, r, r, r, r, id, Running)
	return affected(res, err, fmt.Errorf("task %s is not running", id))
}

// Answer has a task that ended short go on with what the user says: the answer to its agent's question, or how to go
// on. The task is queued again, to run where it ran before, as the same agent's next step, and a publishing it waited
// for is dropped: its run publishes it, if it ends so. A task that has not ended cannot.
func (s *Store) Answer(id, reply string) error { return s.goOn(id, reply, ByUser) }

// GoOnForKamar is Answer when kamar itself, not the user, has the task go on, as with what failed in its pull
// request's CI.
func (s *Store) GoOnForKamar(id, reply string) error { return s.goOn(id, reply, ByKamar) }

// DecidedAlone starts what kamar tells a task to go on with when it has it change decisions of its pull request alone.
var DecidedAlone = reason.DecisionsAgainst.Text() + "decisions it made that go against decisions of the project, and wants them changed."

// userAlso comes before what the user adds to what a task goes on with.
const userAlso = "\n\nThe user also says:\n"

// AddToAnswer adds more to what the user told a task to go on with, for it all to go in one round, and says whether it
// did: only while the task waits to start on it. What kamar itself told it takes nothing, as TakeBack may undo it, but
// for the decisions it changes alone: with more of the user's, the round is theirs.
func (s *Store) AddToAnswer(id, more string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	const last = `(SELECT seq FROM task_replies WHERE task = ? ORDER BY seq DESC LIMIT 1)`
	alone := reason.DecisionsAgainst.Text()
	res, err := tx.Exec(`UPDATE tasks SET reply = reply || ? WHERE id = ? AND state = ? AND reply != ''
		AND ((SELECT by FROM task_replies WHERE seq = `+last+`) = ? OR substr(reply, 1, ?) = ?)`,
		userAlso+more, id, Queued, id, ByUser, len(alone), alone)
	n, err := rows(res, err)
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.Exec(`UPDATE task_replies SET by = ? WHERE seq = `+last, ByUser, id); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) goOn(id, reply, by string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state State
	var own string
	err = tx.QueryRow(`SELECT state, own_issue FROM tasks WHERE id = ?`, id).Scan(&state, &own)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	case err != nil:
		return err
	}
	if own != "" {
		if its, err := takeOver(tx, own, id); err != nil {
			return err
		} else if !its {
			return fmt.Errorf("task %s cannot go on: its issue, %s, was dropped, or another task goes on with it or did it", id, own)
		}
	}
	res, err := tx.Exec(`UPDATE tasks SET state = ?, reply = ?, error = '', stop_asked = '', stopped = '', finished_at = '', lease = '', publish = '', `+toNext+`
		WHERE id = ? AND state IN (?, ?, ?, ?, ?, ?)`, Queued, reply, id, Waiting, NeedsHuman, NotDone, Failed, Cancelled, Done)
	n, err := rows(res, err)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("task %s is %s: only a task that waits for an answer or has ended can go on", id, strings.ReplaceAll(string(state), "_", " "))
	}
	if _, err := tx.Exec(`INSERT INTO task_replies (task, after, by, at, round) SELECT ?, ?, ?, ?, `+toRound+` FROM tasks WHERE id = ?`,
		id, state, by, stamp(time.Now()), id); err != nil {
		return err
	}
	return tx.Commit()
}

// Hold leaves a done task to the user, needing a person for why, as when kamar no longer has its agent go on with its
// pull request on its own. Only a done task can be held.
func (s *Store) Hold(id, why string) error {
	now := stamp(time.Now())
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, error = ?, finished_at = ?, stopped = `+kamarStop+` WHERE id = ? AND state = ?`,
		NeedsHuman, why, now, PartPull, now, why, id, Done)
	return affected(res, err, fmt.Errorf("task %s is not done", id))
}

// TakeBack undoes GoOnForKamar on a task still queued with reply, before it ran: the task is done again, ended at
// finished, and kamar's going on is not kept. It reports whether the task was so.
func (s *Store) TakeBack(id, reply string, finished time.Time) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE tasks SET state = ?, reply = '', finished_at = ?, `+keepsWorktree+` WHERE id = ? AND state = ? AND reply = ?`,
		Done, stamp(finished), id, Queued, reply)
	if n, err := rows(res, err); err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM task_replies WHERE seq = (SELECT max(seq) FROM task_replies WHERE task = ? AND by = ? AND after = ?)`,
		id, ByKamar, Done); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// Next is the queued task that runs next on the computer called machine, kamar's server when empty, without taking it.
func (s *Store) Next(machine string) (Task, bool, error) {
	id, _, ok, err := s.nextFor(MachineKey(machine), nil)
	if err != nil || !ok {
		return Task{}, false, err
	}
	t, err := s.Get(id)
	return t, err == nil, err
}

// EndedShortWith lists the tasks with a pull request that ended without being done, waiting for an answer, needing a
// person, not done or failed, with a round in their report that what kamar or the user told started with prefix,
// oldest first. Which round it was is the caller's to read.
func (s *Store) EndedShortWith(prefix string) ([]Task, error) {
	// The report is read as JSON, whoever wrote it and however it is spaced.
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state IN (?, ?, ?, ?) AND pr_number != 0 AND json_valid(report)
		AND EXISTS (SELECT 1 FROM json_each(report, '$.Rounds') WHERE substr(COALESCE(json_extract(value, '$.Told'), ''), 1, ?) = ?)
		ORDER BY created_at, rowid`, scanLine, Waiting, NeedsHuman, NotDone, Failed, len(prefix), prefix)
}

// NeedingPersonWithPull lists the tasks with a pull request that need a person, oldest first.
func (s *Store) NeedingPersonWithPull() ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? AND pr_number != 0 ORDER BY created_at, rowid`, scanLine, NeedsHuman)
}

// Settle has a task that ended in state from without being done be done, with report, as when the pull request its
// last round was to bring up to date was merged while it ran: nobody has to look at it. It reports whether the task
// was still so.
func (s *Store) Settle(id string, from State, report json.RawMessage) (bool, error) {
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, report = ?, error = '', stopped = '', finished_at = ? WHERE id = ? AND state = ?`,
		Done, string(report), stamp(time.Now()), id, from)
	n, err := rows(res, err)
	if err != nil || n == 0 {
		return false, err
	}
	return true, keepCost(s.db, id)
}

// Leave has a task that ended in state from without being done need a person for why, with report, as when the pull
// request its last round fixed was merged while it ran and what the round did is in no pull request. It reports
// whether the task was still so.
func (s *Store) Leave(id string, from State, report json.RawMessage, why string) (bool, error) {
	now := stamp(time.Now())
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, report = ?, error = ?, finished_at = ?, stopped = `+kamarStop+` WHERE id = ? AND state = ?`,
		NeedsHuman, string(report), why, now, PartPull, now, why, id, from)
	n, err := rows(res, err)
	if err != nil || n == 0 {
		return false, err
	}
	return true, keepCost(s.db, id)
}

// Queued returns the tasks in the queue, oldest first.
func (s *Store) Queued() ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? ORDER BY created_at, rowid`, scanLine, Queued)
}

// QueuedWith lists the queued tasks whose reply starts with prefix, oldest first.
func (s *Store) QueuedWith(prefix string) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? AND substr(reply, 1, ?) = ? ORDER BY created_at, rowid`, scanLine,
		Queued, len(prefix), prefix)
}

// SetPRText keeps, in the report of task id, what kamar wrote in its pull request outside its own sections, as
// factory.Report.PRText, unless the task runs: then its run owns its report. A task the user had go on while its pull
// request was published keeps it, waiting in the queue, for its next run to start from.
func (s *Store) SetPRText(id string, text string) error {
	_, err := s.db.Exec(`UPDATE tasks SET report = json_set(report, '$.PRText', ?) WHERE id = ? AND state != ? AND json_valid(report)`,
		text, id, Running)
	return err
}

// SetPR records the pull request a task got, which settles its publishing.
func (s *Store) SetPR(id string, number int, url string) error {
	res, err := s.db.Exec(`UPDATE tasks SET pr_number = ?, pr_url = ?, publish = '' WHERE id = ?`, number, url, id)
	return affected(res, err, ErrNotFound)
}

// Cancel takes a queued task out of the queue, asks the kamar that runs a running one to stop it, or drops one that
// waits for a person, as Drop does, and reports whether the task is stopping rather than cancelled already; the task
// keeps who stopped it, now, and why. A task that has ended cannot be cancelled, but for one that did not work out and
// still holds the issue of kamar's own it carries out, which is then open again.
func (s *Store) Cancel(id string, by Stop) (stopping bool, err error) {
	at := time.Now()
	now, stop := stamp(at), by.json(at)
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, finished_at = ?, stopped = ?, `+keepsWorktree+` WHERE id = ? AND state IN (?, ?)`, Cancelled, now, stop, id, Queued, Backlog)
	if n, err := rows(res, err); err != nil {
		return false, err
	} else if n > 0 {
		return false, errors.Join(keepCost(s.db, id), settleReviews(s.db))
	}
	res, err = s.db.Exec(`UPDATE tasks SET stop_asked = ?, stopped = ?, moving = 0 WHERE id = ? AND state = ?`, now, stop, id, Running)
	if n, err := rows(res, err); err != nil || n > 0 {
		return n > 0, err
	}
	if n, err := rows(s.drop(id, now, stop)); err != nil {
		return false, err
	} else if n > 0 {
		return false, keepCost(s.db, id)
	}
	res, err = s.db.Exec(`UPDATE tasks SET state = ?, finished_at = ?, stopped = ? WHERE id = ? AND state IN (?, ?) AND EXISTS (SELECT 1 FROM own_issues WHERE task = tasks.id)`,
		Cancelled, now, stop, id, Failed, NotDone)
	if n, err := rows(res, err); err != nil || n > 0 {
		return false, err
	}
	var state State
	err = s.read.QueryRow(`SELECT state FROM tasks WHERE id = ?`, id).Scan(&state)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, fmt.Errorf("%w: %s", ErrNotFound, id)
	case err != nil:
		return false, err
	}
	return false, fmt.Errorf("task %s is %s: it has ended, and only a task that has not can be cancelled", id, strings.ReplaceAll(string(state), "_", " "))
}

func rows(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Drop cancels a task that waits for a person, as when the user picks to cancel it in the decision it waits on, and
// keeps who did, now, and why. Its worktree and branch are left as they are.
func (s *Store) Drop(id string, by Stop) error {
	at := time.Now()
	res, err := s.drop(id, stamp(at), by.json(at))
	if err := affected(res, err, fmt.Errorf("task %s does not wait for a person", id)); err != nil {
		return err
	}
	return keepCost(s.db, id)
}

func (s *Store) drop(id, now, stop string) (sql.Result, error) {
	return s.db.Exec(`UPDATE tasks SET state = ?, finished_at = ?, stopped = ? WHERE id = ? AND state IN (?, ?)`,
		Cancelled, now, stop, id, Waiting, NeedsHuman)
}

// StopAsked reports whether someone asked to stop a task.
func (s *Store) StopAsked(id string) (bool, error) {
	var asked string
	err := s.read.QueryRow(`SELECT stop_asked FROM tasks WHERE id = ?`, id).Scan(&asked)
	return asked != "", err
}

// Abandon marks failed the tasks left running by a kamar that stopped without finishing them, those whose process
// alive says is gone, and returns how many.
func (s *Store) Abandon(why string, alive func(pid int) bool) (int, error) {
	rows, err := s.read.Query(`SELECT id, pid FROM tasks WHERE state = ? AND worker = ''`, Running)
	if err != nil {
		return 0, err
	}
	var gone []string
	for rows.Next() {
		var id string
		var pid int
		if err := rows.Scan(&id, &pid); err != nil {
			rows.Close()
			return 0, err
		}
		if !alive(pid) {
			gone = append(gone, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range gone {
		if ok, err := requeueMoved(s.db, id, nil); err != nil {
			return 0, err
		} else if ok {
			continue
		}
		now := stamp(time.Now())
		if _, err := s.db.Exec(`UPDATE tasks SET state = ?, error = ?, finished_at = ?, stopped = `+kamarStop+`, `+worked+`, `+keepsWorktree+` WHERE id = ? AND state = ?`,
			Failed, why, now, PartRestart, now, why, now, id, Running); err != nil {
			return 0, err
		}
		if err := keepCost(s.db, id); err != nil {
			return 0, err
		}
	}
	return len(gone), settleReviews(s.db)
}

// Waited is how long all that asked the database has waited for its one connection since it was opened.
func (s *Store) Waited() time.Duration { return s.db.Stats().WaitDuration }

// Get returns a task by its id, or by the start of it when only one task's id starts so.
func (s *Store) Get(id string) (Task, error) { return s.get(id, columns, scan) }

// Glance is Get without the whole report, as a list gives the task: for whoever only asks where it stands.
func (s *Store) Glance(id string) (Task, error) { return s.get(id, lineColumns, scanLine) }

// Glances is Glance for the tasks with these whole ids, all at once: those it does not find are left out.
func (s *Store) Glances(ids []string) ([]Task, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE id IN (SELECT value FROM json_each(?))`, scanLine, string(all))
}

func (s *Store) get(id, columns string, scan func(scanner) (Task, error)) (Task, error) {
	found, err := many(s.read, `SELECT `+columns+` FROM tasks WHERE id LIKE ? ESCAPE '\' LIMIT 2`, scan, likePrefix(id))
	switch {
	case err != nil:
		return Task{}, err
	case len(found) == 0 || id == "":
		return Task{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	case len(found) > 1:
		return Task{}, fmt.Errorf("more than one task starts with %s", id)
	}
	return found[0], nil
}

// ForIssue returns the latest task of an issue, of Linear or GitHub, whatever case it is written in, as a list gives it,
// and whether it has one.
func (s *Store) ForIssue(issue string) (Task, bool, error) {
	t, err := scanLine(s.read.QueryRow(`SELECT `+lineColumns+` FROM tasks WHERE issue = ? COLLATE NOCASE ORDER BY created_at DESC, rowid DESC LIMIT 1`, issue))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, false, nil
	}
	return t, err == nil, err
}

// LatestForIssue is the id of the latest task that comes from an issue, "" when it has none, but for those cancelled
// with no pull request merged, which the issue does not go on with.
func (s *Store) LatestForIssue(issue string) (string, error) {
	var id string
	err := s.read.QueryRow(`SELECT id FROM tasks WHERE issue = ? AND (state != ? OR EXISTS (SELECT 1 FROM pulls
			WHERE json_extract(pull, '$.merged') IS NOT NULL AND (task_id = tasks.id OR tasks.pr_url != '' AND json_extract(pull, '$.url') = tasks.pr_url)))
		ORDER BY created_at DESC, rowid DESC LIMIT 1`, issue, Cancelled).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// TasksWithIssue returns every task that comes from an issue, newest first.
func (s *Store) TasksWithIssue() ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE issue != '' ORDER BY created_at DESC, rowid DESC`, scanLine)
}

// List returns the latest tasks, newest first.
func (s *Store) List(limit int) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks ORDER BY created_at DESC, rowid DESC LIMIT ?`, scanLine, limit)
}

// EachSince calls do with each task created from since on, with its whole report, the newest first, until it fails: one
// at a time, for do to keep only what it needs.
func (s *Store) EachSince(since time.Time, do func(Task) error) error {
	rows, err := s.read.Query(`SELECT `+columns+` FROM tasks WHERE created_at >= ? ORDER BY created_at DESC, rowid DESC`, stamp(since))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return err
		}
		if err := do(t); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Happening returns the tasks that run or wait now and those that finished from since on, the newest first. It may
// also return a few that finished a moment before since: who reads them compares the times.
func (s *Store) Happening(since time.Time, limit int) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state IN (?, ?) OR finished_at >= ?
		ORDER BY created_at DESC, rowid DESC LIMIT ?`, scanLine, Running, Queued, fromStamp(since), limit)
}

// OnBoard returns the tasks that are not over, those that did not make it, those with a pull request open and those whose
// pull request could not be opened, whenever that was, and those that ended from since on, the oldest first.
func (s *Store) OnBoard(since time.Time) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state IN (?, ?, ?, ?, ?, ?, ?) OR finished_at >= ?
		OR id IN (SELECT task_id FROM pulls WHERE task_id != '' AND json_extract(pull, '$.state') = 'open')
		OR (state = ? AND pr_url = '' AND instr(error, ?) > 0) ORDER BY created_at, rowid`,
		scanLine, Backlog, Queued, Running, Waiting, NeedsHuman, NotDone, Failed, stamp(since), Done, reason.Publishing.Text())
}

// IssuesWithTask are the issues that have a task, whatever came of it, in lower case.
func (s *Store) IssuesWithTask() (map[string]bool, error) {
	refs, err := many(s.read, `SELECT DISTINCT lower(issue) FROM tasks WHERE issue != ''`, func(row scanner) (string, error) {
		var ref string
		return ref, row.Scan(&ref)
	})
	out := make(map[string]bool, len(refs))
	for _, ref := range refs {
		out[ref] = true
	}
	return out, err
}

// fromStamp is the stamp a column compares with to keep what happened from since on, a second early so that a stamp
// written with fractions of a second is not left out.
func fromStamp(since time.Time) string { return stamp(since.Truncate(time.Second).Add(-time.Second)) }

// Running returns the tasks running now, on kamar's server or on any computer, oldest first.
func (s *Store) Running() ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? ORDER BY started_at, rowid`, scanLine, Running)
}

// QueuedOn is how many tasks wait in the queue of each computer, by its name, and of kamar's server, with none.
func (s *Store) QueuedOn() (map[string]int, error) {
	out := map[string]int{}
	_, err := many(s.read, `SELECT machine, count(*) FROM tasks WHERE state = ? GROUP BY machine`, func(row scanner) (int, error) {
		var machine string
		var n int
		err := row.Scan(&machine, &n)
		out[machine] = n
		return n, err
	}, Queued)
	return out, err
}

// RunningIDs are the ids of the tasks running now, oldest first.
func (s *Store) RunningIDs() ([]string, error) {
	return many(s.read, `SELECT id FROM tasks WHERE state = ? ORDER BY started_at, rowid`, func(row scanner) (string, error) {
		var id string
		return id, row.Scan(&id)
	}, Running)
}

// SetUsage keeps the plan's usage as the latest run reported it.
func (s *Store) SetUsage(u agent.Usage) error {
	return s.SetUsageAt(u, time.Now())
}

// SetUsageAt is SetUsage with the usage read at at, on kamar's server.
func (s *Store) SetUsageAt(u agent.Usage, at time.Time) error {
	return s.SetUsageOf("", u, at)
}

// keptUsage is the plan's usage as the store keeps it, with the account it is of when kamar knows it.
type keptUsage struct {
	agent.Usage
	Account string `json:",omitempty"`
}

// SetUsageOf keeps the plan's usage a run on the computer called machine, kamar's server when empty, read at at: as
// that of the account whose folder it ran with, and as the plan of the tasks while they still spend it. A run may end
// with the account the tasks had when it started, after they moved to another: what it says is not the other's. A
// usage that says no folder, as from a kamar of before, is of the account of the tasks. One the plan's limit reported,
// which may know only the window that is full, keeps what the store had of the other, unless that was another
// account's.
func (s *Store) SetUsageOf(machine string, u agent.Usage, at time.Time) error {
	whose, theirs, err := s.accountOfRun(machine, u.Folder)
	if err != nil {
		return err
	}
	u.Folder = ""
	if err := s.SetAccountUsage(whose, u, at); err != nil {
		return err
	}
	if !theirs {
		return nil
	}
	if u.Status == "rejected" && (u.FiveHour == (agent.Window{}) || u.SevenDay == (agent.Window{})) {
		if had, _, err := s.keptUsage(); err == nil && (had.Account == whose || had.Account == "" || whose == "") {
			if u.FiveHour == (agent.Window{}) {
				u.FiveHour = had.FiveHour
			}
			if u.SevenDay == (agent.Window{}) {
				u.SevenDay = had.SevenDay
			}
		}
	}
	data, err := json.Marshal(keptUsage{u, whose})
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO usage (id, usage, updated_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET usage = excluded.usage, updated_at = excluded.updated_at`, string(data), stamp(at))
	return err
}

// accountOfRun is whose account a run on the computer called machine spent, by the folder of the configuration it ran
// with, and whether the tasks there still spend it; with no folder, that of the tasks. Empty when kamar does not know
// whose the folder is.
func (s *Store) accountOfRun(machine, folder string) (string, bool, error) {
	tasks, err := s.TasksAccount(machine)
	if err != nil || folder == "" {
		return tasks, true, err
	}
	a, err := s.MachineAccountsOf(machine)
	if err != nil {
		return "", false, err
	}
	for _, k := range a.Accounts.Known {
		if k.Folder == folder && k.SignedIn && k.Email != "" {
			return k.Email, tasks == "" || k.Email == tasks, nil
		}
	}
	// A computer that has not said its accounts, or one that says its tasks run with that folder still.
	if a.Accounts.Tasks == "" || a.Accounts.Tasks == folder {
		return tasks, true, nil
	}
	return "", false, nil
}

// Usage is the plan's usage as the latest run reported it, and when; zero before any run.
func (s *Store) Usage() (agent.Usage, time.Time, error) {
	u, at, err := s.keptUsage()
	return u.Usage, at, err
}

// UsageAccount is whose plan Usage is of, empty while kamar does not know whose account the tasks spend.
func (s *Store) UsageAccount() (string, error) {
	u, _, err := s.keptUsage()
	return u.Account, err
}

func (s *Store) keptUsage() (keptUsage, time.Time, error) {
	var data, at string
	err := s.read.QueryRow(`SELECT usage, updated_at FROM usage`).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return keptUsage{}, time.Time{}, nil
	}
	if err != nil {
		return keptUsage{}, time.Time{}, err
	}
	var u keptUsage
	if err := json.Unmarshal([]byte(data), &u); err != nil {
		return u, time.Time{}, err
	}
	return u, parse(at), nil
}

// UsageRead is one time kamar asked Claude Code for the plan's usage while the queue waited for it, apart from any
// task: when, and what it cost, as Claude Code estimates it, its tokens and how long it took.
type UsageRead struct {
	At      time.Time
	USD     float64
	Tokens  agent.Tokens
	Seconds int64
}

// AddUsageRead keeps what a reading of the plan's usage cost.
func (s *Store) AddUsageRead(r UsageRead) error {
	tokens, err := json.Marshal(r.Tokens)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO usage_reads (at, usd, tokens, seconds) VALUES (?, ?, ?, ?)`, stamp(r.At), r.USD, string(tokens), r.Seconds)
	return err
}

// UsageReads are the readings of the plan's usage since a time, the oldest first.
func (s *Store) UsageReads(since time.Time) ([]UsageRead, error) {
	rows, err := s.read.Query(`SELECT at, usd, tokens, seconds FROM usage_reads WHERE at >= ? ORDER BY at`, stamp(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageRead
	for rows.Next() {
		var r UsageRead
		var at, tokens string
		if err := rows.Scan(&at, &r.USD, &tokens, &r.Seconds); err != nil {
			return nil, err
		}
		r.At = parse(at)
		_ = json.Unmarshal([]byte(tokens), &r.Tokens)
		out = append(out, r)
	}
	return out, rows.Err()
}

const columns = `id, issue, source, base, text, gates, wants_pr, state, report, pr_number, pr_url, error, created_at, started_at, finished_at, stop_asked, proposal, machine, worker, lease, reply, publish, first_started_at, worked, plan, issue_read, stopped, start_mode, after_tasks, position, demoted, schedule, guard, report_only, investigates, chat, placed, next_machine, moving, ran_on, handed != '', own_gates, own_issue, files, coalesce((SELECT repo || '#' || number FROM pull_reviews WHERE task = tasks.id), '')`

// lineColumns are columns with what lists show of the report in its place, for a list never to read the reports whole.
var lineColumns = strings.Replace(columns, " report,", ` coalesce((SELECT outline FROM task_outlines WHERE task = tasks.id), ''),`, 1)

type scanner interface{ Scan(...any) error }

// scanLine is scan for a row of lineColumns.
func scanLine(row scanner) (Task, error) {
	t, err := scan(row)
	t.Report, t.Outline = nil, t.Report
	return t, err
}

func scan(row scanner) (Task, error) {
	var t Task
	var g, report, created, started, finished, stop, lease, publish, first, stopped, after, demoted, investigates, files string
	var secs int64
	if err := row.Scan(&t.ID, &t.Issue, &t.Source, &t.Base, &t.Text, &g, &t.WantsPR, &t.State, &report, &t.PRNumber, &t.PRURL, &t.Error,
		&created, &started, &finished, &stop, &t.Proposal, &t.Machine, &t.Worker, &lease, &t.Reply, &publish, &first, &secs, &t.Plan, &t.IssueRead, &stopped,
		&t.Start, &after, &t.Position, &demoted, &t.Schedule, &t.Guard, &t.ReportOnly, &investigates, &t.Chat, &t.Placed, &t.Next, &t.Moving, &t.RanOn, &t.Handed, &t.OwnGates, &t.OwnIssue, &files, &t.Reviews); err != nil {
		return t, err
	}
	if investigates != "" {
		var e TrackedError
		if json.Unmarshal([]byte(investigates), &e) == nil {
			t.Investigates = &e
		}
	}
	_ = json.Unmarshal([]byte(after), &t.After)
	if files != "[]" {
		_ = json.Unmarshal([]byte(files), &t.Files)
	}
	if demoted != "" {
		var d Demotion
		if json.Unmarshal([]byte(demoted), &d) == nil {
			t.Demoted = &d
		}
	}
	if stopped != "" {
		var st Stop
		if json.Unmarshal([]byte(stopped), &st) == nil {
			t.Stopped = &st
		}
	}
	t.FirstStarted, t.Worked = parse(first), time.Duration(secs)*time.Second
	t.Publishing = publish != ""
	t.Lease = parse(lease)
	if err := json.Unmarshal([]byte(g), &t.Gates); err != nil {
		return t, err
	}
	if report != "" {
		t.Report = json.RawMessage(report)
	}
	t.Created, t.Started, t.Finished, t.StopAsked = parse(created), parse(started), parse(finished), parse(stop)
	return t, nil
}

// AlsoInvestigates adds e to the issues the task id looks into, or, with add false, takes it out of them: an error that
// joins the incident it investigates, or that kamar takes back from it.
func (s *Store) AlsoInvestigates(id string, e TrackedError, add bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var data string
	if err := tx.QueryRow(`SELECT investigates FROM tasks WHERE id = ?`, id).Scan(&data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var first TrackedError
	if data == "" || json.Unmarshal([]byte(data), &first) != nil {
		return nil
	}
	same := func(o TrackedError) bool { return o.Tracker == e.Tracker && o.ID == e.ID }
	first.Also = slices.DeleteFunc(first.Also, same)
	if add && !same(first) {
		e.Also = nil
		first.Also = append(first.Also, e)
	}
	if _, err := tx.Exec(`UPDATE tasks SET investigates = ? WHERE id = ?`, trackedJSON(&first), id); err != nil {
		return err
	}
	return tx.Commit()
}

// trackedJSON is the column of the error a task looks into: empty for none.
func trackedJSON(e *TrackedError) string {
	if e == nil {
		return ""
	}
	data, _ := json.Marshal(e)
	return string(data)
}

func affected(res sql.Result, err, none error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmpErr(err, none)
	}
	return nil
}

func cmpErr(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

func likePrefix(id string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(id) + "%"
}

func isUnique(err error) bool { return strings.Contains(err.Error(), "UNIQUE") }

func nonNil(g []gates.Gate) []gates.Gate {
	if g == nil {
		return []gates.Gate{}
	}
	return g
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parse(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func newID() string {
	raw := make([]byte, 4)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// ErrBusy marks a task that runs, or waits to, and so cannot be changed or removed.
var ErrBusy = errors.New("the task is running or queued")

// SetText rewrites what a task of the backlog asks, before it starts.
func (s *Store) SetText(id, text string) error {
	res, err := s.db.Exec(`UPDATE tasks SET text = ?, edited = ? WHERE id = ? AND state = ?`,
		text, time.Now().UTC().Format(time.RFC3339Nano), id, Backlog)
	return affected(res, err, fmt.Errorf("%w: only a task of the backlog can be edited", ErrBusy))
}

// SetPlanned rewrites what a running task asks with the task its planner made of its issue.
func (s *Store) SetPlanned(id, text string) error {
	res, err := s.db.Exec(`UPDATE tasks SET text = ? WHERE id = ? AND state = ?`, text, id, Running)
	return affected(res, err, fmt.Errorf("task %s is not running", id))
}

// Delete removes a task that does not run nor wait to run. The issue of kamar's own it did stays done, or goes on by the
// pull request the task leaves open.
func (s *Store) Delete(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := leaveIssue(tx, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM tasks WHERE id = ? AND state NOT IN (?, ?, ?)`, id, Queued, Running, Waiting)
	if err := affected(res, err, fmt.Errorf("%w: stop it before removing it", ErrBusy)); err != nil {
		return err
	}
	for _, table := range []string{"live_changes", "task_costs", "task_measures", "merge_misses"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE task = ?`, id); err != nil {
			return err
		}
	}
	if err := leaveAfterDeploy(tx, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM follows WHERE kind IN (?, ?) AND target = ?`, FollowTask, FollowSkip, id); err != nil {
		return err
	}
	return tx.Commit()
}

// TaskMessage is what the user said to a task's agent while it worked, and when it reached the agent, if it did.
type TaskMessage struct {
	Seq       int64     `json:"seq"`
	Text      string    `json:"text"`
	At        time.Time `json:"at"`
	Delivered time.Time `json:"delivered,omitzero"`
	// Sender is "kamar" for what kamar itself told the agent, and empty for what the user said.
	Sender string `json:"sender,omitempty"`
}

// SayToTask keeps what the user says to a running task's agent, for it to read while it works.
func (s *Store) SayToTask(id, text string) (TaskMessage, error) {
	m := TaskMessage{Text: text, At: time.Now().UTC().Truncate(time.Second)}
	res, err := s.db.Exec(`INSERT INTO task_messages (task, text, at) SELECT id, ?, ? FROM tasks WHERE id = ? AND state = ?`, text, stamp(m.At), id, Running)
	if err := affected(res, err, fmt.Errorf("%w: only a running task's agent can be told something", ErrBusy)); err != nil {
		return m, err
	}
	m.Seq, _ = res.LastInsertId()
	return m, nil
}

// TellTaskForKamar keeps what kamar itself tells a running task's agent, for it to read while it works, as SayToTask
// does what the user says; it does not count as the user's. It returns the message's number, and false when the task
// was not running.
func (s *Store) TellTaskForKamar(id, text string) (int64, bool, error) {
	res, err := s.db.Exec(`INSERT INTO task_messages (task, text, at, sender) SELECT id, ?, ?, 'kamar' FROM tasks WHERE id = ? AND state = ?`,
		text, stamp(time.Now()), id, Running)
	if err != nil {
		return 0, false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return 0, false, err
	}
	seq, err := res.LastInsertId()
	return seq, err == nil, err
}

// KamarMessageDelivered says whether the agent read what kamar told it in message seq; a message that is gone counts
// as not read.
func (s *Store) KamarMessageDelivered(seq int64) (bool, error) {
	var delivered string
	err := s.read.QueryRow(`SELECT delivered FROM task_messages WHERE seq = ? AND sender = 'kamar'`, seq).Scan(&delivered)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return delivered != "", err
}

// DropKamarMessage removes what kamar told an agent in message seq, if the agent did not read it yet, and says
// whether it did; once removed, no agent reads it.
func (s *Store) DropKamarMessage(seq int64) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM task_messages WHERE seq = ? AND sender = 'kamar' AND delivered = ''`, seq)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// TakeMessages are what the user said to a task's agent and it has not read yet, which from now on it has.
func (s *Store) TakeMessages(id string) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT seq, text FROM task_messages WHERE task = ? AND delivered = '' ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	var seqs []int64
	var texts []string
	for rows.Next() {
		var seq int64
		var text string
		if err := rows.Scan(&seq, &text); err != nil {
			rows.Close()
			return nil, err
		}
		seqs, texts = append(seqs, seq), append(texts, text)
	}
	rows.Close()
	now := stamp(time.Now())
	for _, seq := range seqs {
		if _, err := tx.Exec(`UPDATE task_messages SET delivered = ? WHERE seq = ?`, now, seq); err != nil {
			return nil, err
		}
	}
	return texts, tx.Commit()
}

// TaskMessages is everything the user, and kamar itself, said to a task's agent while it worked, in order.
func (s *Store) TaskMessages(id string) ([]TaskMessage, error) {
	return many(s.read, `SELECT seq, text, at, delivered, sender FROM task_messages WHERE task = ? ORDER BY seq`, func(row scanner) (TaskMessage, error) {
		var m TaskMessage
		var at, delivered string
		err := row.Scan(&m.Seq, &m.Text, &at, &delivered, &m.Sender)
		m.At, m.Delivered = parse(at), parse(delivered)
		return m, err
	}, id)
}
