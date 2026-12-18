// Package store keeps kamar's tasks and what came of them in one SQLite file, written only by kamar.
package store

import (
	"crypto/rand"
	"database/sql"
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
// when someone asked to stop it while it ran.
type Task struct {
	ID        string
	Issue     string
	Source    string
	Base      string
	Text      string
	Gates     []gates.Gate
	WantsPR   bool
	State     State
	Report    json.RawMessage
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
	// Chat is the conversation of the user's with kamar whose agent made it, if one did.
	Chat string `json:",omitempty"`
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

// Store is the database.
type Store struct {
	db *sql.DB
	// firing keeps two runs of a scheduled task from making a task each at once.
	firing sync.Mutex
}

// DB is the database itself, for what keeps tables of its own in it, such as the vault of secrets.
func (s *Store) DB() *sql.DB { return s.db }

// migrations are the steps that make the database, in order; one applied steps up PRAGMA user_version. A published
// step is never edited, as databases that ran it would not run it again: what changes goes in a new step at the end,
// which TestPublishedMigrationsAreNotEdited enforces.
var migrations = []string{`
CREATE TABLE tasks (
	id          TEXT PRIMARY KEY,
	source      TEXT NOT NULL,
	base        TEXT NOT NULL DEFAULT '',
	text        TEXT NOT NULL,
	gates       TEXT NOT NULL DEFAULT '[]',
	wants_pr    INTEGER NOT NULL DEFAULT 0,
	state       TEXT NOT NULL,
	report      TEXT NOT NULL DEFAULT '',
	pr_number   INTEGER NOT NULL DEFAULT 0,
	pr_url      TEXT NOT NULL DEFAULT '',
	error       TEXT NOT NULL DEFAULT '',
	pid         INTEGER NOT NULL DEFAULT 0,
	created_at  TEXT NOT NULL,
	started_at  TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX tasks_state ON tasks(state, created_at);
CREATE TABLE usage (
	id         INTEGER PRIMARY KEY CHECK (id = 1),
	usage      TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`, `
ALTER TABLE tasks ADD COLUMN issue TEXT NOT NULL DEFAULT '';
CREATE INDEX tasks_issue ON tasks(issue) WHERE issue != '';`, `
CREATE TABLE pulls (
	repo       TEXT NOT NULL,
	number     INTEGER NOT NULL,
	pull       TEXT NOT NULL,
	files      TEXT NOT NULL DEFAULT '[]',
	task_id    TEXT NOT NULL DEFAULT '',
	brief      TEXT NOT NULL DEFAULT '',
	brief_sha  TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (repo, number)
);
CREATE TABLE releases (
	repo  TEXT NOT NULL,
	name  TEXT NOT NULL,
	sha   TEXT NOT NULL,
	at    TEXT NOT NULL,
	pulls TEXT NOT NULL DEFAULT '[]',
	PRIMARY KEY (repo, name)
);
CREATE TABLE synced (
	repo TEXT PRIMARY KEY,
	at   TEXT NOT NULL
);`, `
ALTER TABLE tasks ADD COLUMN stop_asked TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE tasks ADD COLUMN proposal TEXT NOT NULL DEFAULT '';
CREATE TABLE conversations (
	id         TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	digest     TEXT NOT NULL DEFAULT '',
	title      TEXT NOT NULL DEFAULT '',
	session    TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX conversations_digest ON conversations(kind, digest, created_at);
CREATE TABLE messages (
	conversation TEXT NOT NULL REFERENCES conversations(id),
	seq          INTEGER NOT NULL,
	role         TEXT NOT NULL,
	text         TEXT NOT NULL,
	at           TEXT NOT NULL,
	PRIMARY KEY (conversation, seq)
);
CREATE TABLE proposals (
	id           TEXT PRIMARY KEY,
	conversation TEXT NOT NULL DEFAULT '',
	why          TEXT NOT NULL DEFAULT '',
	items        TEXT NOT NULL,
	state        TEXT NOT NULL,
	created_at   TEXT NOT NULL,
	decided_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX proposals_conversation ON proposals(conversation, created_at);`, `
CREATE TABLE devices (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL,
	seen_at    TEXT NOT NULL DEFAULT ''
);
CREATE TABLE pairings (
	id         TEXT PRIMARY KEY,
	code       TEXT NOT NULL UNIQUE,
	name       TEXT NOT NULL,
	created_at TEXT NOT NULL,
	token      TEXT NOT NULL DEFAULT ''
);`, `
ALTER TABLE messages ADD COLUMN tools TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE conversations ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE conversations ADD COLUMN effort TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN context TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN model TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE flags (
	name TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`, `
ALTER TABLE conversations ADD COLUMN project TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE subscriptions (
	endpoint   TEXT PRIMARY KEY,
	device     TEXT NOT NULL,
	p256dh     TEXT NOT NULL,
	auth       TEXT NOT NULL,
	lang       TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	sent_at    TEXT NOT NULL DEFAULT '',
	error      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX subscriptions_device ON subscriptions(device);`, `
CREATE INDEX pairings_created ON pairings(created_at);`, `
ALTER TABLE synced ADD COLUMN visibility TEXT NOT NULL DEFAULT '';
ALTER TABLE pulls ADD COLUMN brief_asked TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE tasks ADD COLUMN machine TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN worker TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN lease TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN machine TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN slots INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN worked_at TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE releases ADD COLUMN notes TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE brain_files (
	path       TEXT PRIMARY KEY,
	sha        TEXT NOT NULL,
	content    BLOB NOT NULL,
	updated_at TEXT NOT NULL,
	machine    TEXT NOT NULL DEFAULT ''
);
CREATE TABLE brain_history (
	seq     INTEGER PRIMARY KEY AUTOINCREMENT,
	path    TEXT NOT NULL,
	sha     TEXT NOT NULL,
	base    TEXT NOT NULL DEFAULT '',
	content BLOB NOT NULL,
	at      TEXT NOT NULL,
	machine TEXT NOT NULL DEFAULT '',
	op      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX brain_history_path ON brain_history(path, seq);`, `
ALTER TABLE tasks ADD COLUMN reply TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE task_messages (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	task      TEXT NOT NULL,
	text      TEXT NOT NULL,
	at        TEXT NOT NULL,
	delivered TEXT NOT NULL DEFAULT ''
);
CREATE INDEX task_messages_task ON task_messages(task, seq);
ALTER TABLE conversations ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
ALTER TABLE conversations ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
CREATE INDEX conversations_updated ON conversations(updated_at, id);`, `
ALTER TABLE conversations ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE conversations ADD COLUMN base TEXT NOT NULL DEFAULT '';
ALTER TABLE conversations ADD COLUMN machine TEXT NOT NULL DEFAULT '';
ALTER TABLE conversations ADD COLUMN branch TEXT NOT NULL DEFAULT '';
ALTER TABLE conversations ADD COLUMN untrusted INTEGER NOT NULL DEFAULT 0;
ALTER TABLE conversations ADD COLUMN changes TEXT NOT NULL DEFAULT '';
ALTER TABLE conversations ADD COLUMN pr TEXT NOT NULL DEFAULT '';
CREATE TABLE session_turns (
	seq        INTEGER PRIMARY KEY AUTOINCREMENT,
	session    TEXT NOT NULL,
	message    INTEGER NOT NULL,
	text       TEXT NOT NULL,
	machine    TEXT NOT NULL,
	state      TEXT NOT NULL DEFAULT 'queued',
	device     TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	stop_asked TEXT NOT NULL DEFAULT '',
	action     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX session_turns_machine ON session_turns(machine, state);`, `
CREATE TABLE session_messages (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	session   TEXT NOT NULL,
	message   INTEGER NOT NULL,
	text      TEXT NOT NULL,
	delivered TEXT NOT NULL DEFAULT ''
);
CREATE INDEX session_messages_session ON session_messages(session, seq);
CREATE TABLE cached (
	key   TEXT PRIMARY KEY,
	value BLOB NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	at    TEXT NOT NULL
);`, `
ALTER TABLE tasks ADD COLUMN cleanup TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE follows (
	session    TEXT NOT NULL,
	kind       TEXT NOT NULL,
	target     TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (session, kind, target)
);
CREATE INDEX follows_target ON follows(kind, target);`, `
ALTER TABLE tasks ADD COLUMN publish TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE release_holds (
	repo    TEXT PRIMARY KEY,
	base    TEXT NOT NULL,
	session TEXT NOT NULL DEFAULT '',
	machine TEXT NOT NULL DEFAULT '',
	user    INTEGER NOT NULL DEFAULT 0,
	since   TEXT NOT NULL
);
CREATE TABLE release_checks (
	repo    TEXT NOT NULL,
	base    TEXT NOT NULL,
	item    TEXT NOT NULL,
	session TEXT NOT NULL DEFAULT '',
	machine TEXT NOT NULL DEFAULT '',
	user    INTEGER NOT NULL DEFAULT 0,
	at      TEXT NOT NULL,
	PRIMARY KEY (repo, base, item)
);`, `
ALTER TABLE proposals ADD COLUMN task TEXT NOT NULL DEFAULT '';
ALTER TABLE proposals ADD COLUMN replaced_by TEXT NOT NULL DEFAULT '';
CREATE INDEX proposals_task ON proposals(task, state);`, `
ALTER TABLE tasks ADD COLUMN first_started_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN worked INTEGER NOT NULL DEFAULT 0;
CREATE TABLE task_replies (
	seq   INTEGER PRIMARY KEY AUTOINCREMENT,
	task  TEXT NOT NULL,
	after TEXT NOT NULL,
	by    TEXT NOT NULL,
	at    TEXT NOT NULL
);
CREATE INDEX task_replies_task ON task_replies(task, seq);`, `
CREATE TABLE IF NOT EXISTS task_messages (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	task      TEXT NOT NULL,
	text      TEXT NOT NULL,
	at        TEXT NOT NULL,
	delivered TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS task_messages_task ON task_messages(task, seq);`, `
ALTER TABLE tasks ADD COLUMN plan INTEGER NOT NULL DEFAULT 0;`, `
ALTER TABLE tasks ADD COLUMN issue_read TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE usage_reads (
	at      TEXT NOT NULL,
	usd     REAL NOT NULL DEFAULT 0,
	tokens  TEXT NOT NULL DEFAULT '{}',
	seconds INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX usage_reads_at ON usage_reads(at);`, `
CREATE TABLE inbox_marks (
	key  TEXT PRIMARY KEY,
	read INTEGER NOT NULL DEFAULT 0,
	gone INTEGER NOT NULL DEFAULT 0,
	at   TEXT NOT NULL
);
CREATE INDEX inbox_marks_at ON inbox_marks(at);`, `
ALTER TABLE devices ADD COLUMN version TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE chats (
	id         TEXT PRIMARY KEY,
	title      TEXT NOT NULL DEFAULT '',
	machine    TEXT NOT NULL DEFAULT '',
	device     TEXT NOT NULL DEFAULT '',
	repo       TEXT NOT NULL DEFAULT '',
	model      TEXT NOT NULL DEFAULT '',
	permission TEXT NOT NULL DEFAULT '',
	session    TEXT NOT NULL DEFAULT '',
	state      TEXT NOT NULL,
	running    INTEGER NOT NULL DEFAULT 0,
	lost       INTEGER NOT NULL DEFAULT 0,
	follows    TEXT NOT NULL DEFAULT '',
	cost       REAL NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX chats_updated ON chats(updated_at);
CREATE INDEX chats_running ON chats(running, device);
CREATE TABLE chat_events (
	chat TEXT NOT NULL,
	seq  INTEGER NOT NULL,
	kind TEXT NOT NULL,
	data TEXT NOT NULL,
	at   TEXT NOT NULL,
	PRIMARY KEY (chat, seq)
);
CREATE TABLE chat_commands (
	seq        INTEGER PRIMARY KEY AUTOINCREMENT,
	chat       TEXT NOT NULL,
	device     TEXT NOT NULL,
	kind       TEXT NOT NULL,
	data       TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	delivered  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX chat_commands_device ON chat_commands(device, delivered, seq);
CREATE INDEX chat_commands_chat ON chat_commands(chat, kind, delivered);`, `
CREATE TABLE live_changes (
	task TEXT PRIMARY KEY,
	data TEXT NOT NULL,
	at   TEXT NOT NULL
);`, `
CREATE TABLE pull_answers (
	repo     TEXT NOT NULL,
	number   INTEGER NOT NULL,
	id       TEXT NOT NULL,
	what     TEXT NOT NULL DEFAULT '',
	choice   TEXT NOT NULL,
	note     TEXT NOT NULL DEFAULT '',
	proposal TEXT NOT NULL DEFAULT '',
	task     TEXT NOT NULL DEFAULT '',
	draft    TEXT NOT NULL DEFAULT '',
	posted   TEXT NOT NULL DEFAULT '',
	dropped  INTEGER NOT NULL DEFAULT 0,
	at       TEXT NOT NULL,
	PRIMARY KEY (repo, number, id)
);`, `
ALTER TABLE pull_answers ADD COLUMN instead TEXT NOT NULL DEFAULT '';
ALTER TABLE pull_answers ADD COLUMN kind TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE chats ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chats ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chats ADD COLUMN named INTEGER NOT NULL DEFAULT 0;`, `
ALTER TABLE tasks ADD COLUMN stopped TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE tasks ADD COLUMN start_mode TEXT NOT NULL DEFAULT 'manual';
ALTER TABLE tasks ADD COLUMN after_tasks TEXT NOT NULL DEFAULT '[]';
ALTER TABLE tasks ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN demoted TEXT NOT NULL DEFAULT '';
UPDATE tasks SET position = rowid;`, `
CREATE TABLE schedules (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	source     TEXT NOT NULL,
	text       TEXT NOT NULL,
	timing     TEXT NOT NULL,
	start_mode TEXT NOT NULL,
	machine    TEXT NOT NULL DEFAULT '',
	enabled    INTEGER NOT NULL DEFAULT 1,
	next_at    TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE schedule_runs (
	seq      INTEGER PRIMARY KEY AUTOINCREMENT,
	schedule TEXT NOT NULL,
	at       TEXT NOT NULL,
	by       TEXT NOT NULL,
	task     TEXT NOT NULL DEFAULT '',
	skipped  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX schedule_runs_schedule ON schedule_runs(schedule, seq);
ALTER TABLE tasks ADD COLUMN schedule TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE tasks ADD COLUMN edited TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE devices ADD COLUMN updating INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN outdated_at TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN outdated_version TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE guards (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	kind       TEXT NOT NULL,
	repos      TEXT NOT NULL DEFAULT '[]',
	start_mode TEXT NOT NULL,
	cap        INTEGER NOT NULL DEFAULT 0,
	machine    TEXT NOT NULL DEFAULT '',
	enabled    INTEGER NOT NULL DEFAULT 1,
	options    TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE guard_runs (
	seq     INTEGER PRIMARY KEY AUTOINCREMENT,
	guard   TEXT NOT NULL,
	at      TEXT NOT NULL,
	repo    TEXT NOT NULL DEFAULT '',
	key     TEXT NOT NULL,
	outcome TEXT NOT NULL,
	subject TEXT NOT NULL DEFAULT '',
	detail  TEXT NOT NULL DEFAULT '',
	who     TEXT NOT NULL DEFAULT '',
	url     TEXT NOT NULL DEFAULT '',
	task    TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX guard_runs_key ON guard_runs(guard, key);
CREATE INDEX guard_runs_at ON guard_runs(at);
ALTER TABLE tasks ADD COLUMN guard TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE note_reads (
	seq      INTEGER PRIMARY KEY AUTOINCREMENT,
	at       TEXT NOT NULL,
	path     TEXT NOT NULL,
	via      TEXT NOT NULL,
	prompted INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX note_reads_at ON note_reads(at);`, `
CREATE TABLE note_marks (
	seq  INTEGER PRIMARY KEY AUTOINCREMENT,
	task TEXT NOT NULL,
	at   TEXT NOT NULL,
	path TEXT NOT NULL,
	kind TEXT NOT NULL,
	why  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX note_marks_task ON note_marks(task);`, `
ALTER TABLE tasks ADD COLUMN report_only INTEGER NOT NULL DEFAULT 0;
ALTER TABLE schedules ADD COLUMN report INTEGER NOT NULL DEFAULT 0;`, `
ALTER TABLE devices ADD COLUMN memory TEXT NOT NULL DEFAULT '';
CREATE TABLE machine_settings (
	name   TEXT PRIMARY KEY,
	slots  INTEGER NOT NULL,
	memory TEXT NOT NULL DEFAULT ''
);`, `
CREATE TABLE merge_checks (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	task     TEXT NOT NULL UNIQUE,
	machine  TEXT NOT NULL,
	ask      TEXT NOT NULL,
	mark     TEXT NOT NULL,
	worker   TEXT NOT NULL DEFAULT '',
	seen     TEXT NOT NULL DEFAULT '',
	done     INTEGER NOT NULL DEFAULT 0,
	result   TEXT NOT NULL DEFAULT '',
	failure  TEXT NOT NULL DEFAULT '',
	up_to    TEXT NOT NULL DEFAULT '',
	asked_at TEXT NOT NULL
);
CREATE INDEX merge_checks_machine ON merge_checks(machine, done);`, `
ALTER TABLE tasks ADD COLUMN investigates TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE guard_runs ADD COLUMN incident TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN cause TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN issue TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN seen TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN data TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN tasked_at TEXT NOT NULL DEFAULT '';
CREATE INDEX guard_runs_incident ON guard_runs(guard, incident);
CREATE INDEX guard_runs_issue ON guard_runs(guard, issue);
CREATE TABLE guard_counts (
	guard TEXT NOT NULL,
	issue TEXT NOT NULL,
	at    TEXT NOT NULL,
	count INTEGER NOT NULL
);
CREATE INDEX guard_counts_issue ON guard_counts(guard, issue, at);
ALTER TABLE task_messages ADD COLUMN sender TEXT NOT NULL DEFAULT '';
UPDATE guard_runs SET issue = substr(key, 7), cause = 'new'
	WHERE key LIKE 'error:%' AND issue = '' AND guard IN (SELECT id FROM guards WHERE kind = 'errors');
INSERT OR IGNORE INTO flags (name, value, updated_at)
	SELECT 'guard-watching:' || id, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM guards WHERE kind = 'errors';`, `
ALTER TABLE chats ADD COLUMN provider TEXT NOT NULL DEFAULT 'claude';
ALTER TABLE chats ADD COLUMN worktree INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chats ADD COLUMN base TEXT NOT NULL DEFAULT '';
ALTER TABLE chats ADD COLUMN worktree_left TEXT NOT NULL DEFAULT '';
ALTER TABLE chats ADD COLUMN queue_held INTEGER NOT NULL DEFAULT 0;
UPDATE chats SET worktree = 1 WHERE repo != '' AND repo NOT LIKE '/%';
CREATE TABLE chat_queue (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	chat       TEXT NOT NULL,
	text       TEXT NOT NULL,
	files      TEXT NOT NULL DEFAULT '',
	data       TEXT NOT NULL DEFAULT '',
	now        INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX chat_queue_chat ON chat_queue(chat, id);`, `
CREATE TABLE chat_changes (
	chat TEXT NOT NULL,
	seq  INTEGER NOT NULL,
	data TEXT NOT NULL,
	at   TEXT NOT NULL,
	PRIMARY KEY (chat, seq)
);
CREATE INDEX chats_session ON chats(session);
ALTER TABLE tasks ADD COLUMN chat TEXT NOT NULL DEFAULT '';
CREATE INDEX tasks_chat ON tasks(chat);`, `
ALTER TABLE tasks ADD COLUMN placed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN next_machine TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN moving INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN moved_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN ran_on TEXT NOT NULL DEFAULT '';
UPDATE tasks SET ran_on = CASE machine WHEN '' THEN 'server' ELSE machine END WHERE started_at != '';
UPDATE tasks SET placed = 1 WHERE machine != '';
ALTER TABLE devices ADD COLUMN asked_at TEXT NOT NULL DEFAULT '';
CREATE TABLE machine_places (
	name     TEXT PRIMARY KEY,
	repos    TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE task_leftovers (
	task    TEXT NOT NULL,
	machine TEXT NOT NULL,
	PRIMARY KEY (task, machine)
);`, `
ALTER TABLE chats ADD COLUMN effort TEXT NOT NULL DEFAULT '';`, `
CREATE TABLE chat_accounts (
	machine  TEXT PRIMARY KEY,
	named    INTEGER NOT NULL DEFAULT 0,
	folder   TEXT NOT NULL DEFAULT '',
	state    TEXT NOT NULL DEFAULT '',
	usage    TEXT NOT NULL DEFAULT '',
	usage_at TEXT NOT NULL DEFAULT ''
);`, `
ALTER TABLE chats ADD COLUMN claude_config TEXT NOT NULL DEFAULT '';`}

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
	return &Store{db: db}, nil
}

func migrate(db *sql.DB) error { return migrateTo(db, len(migrations)) }

func migrateTo(db *sql.DB, to int) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for i := version; i < to; i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

// Add queues a task and returns it with its new id.
func (s *Store) Add(t Task) (Task, error) {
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
	place := `(SELECT coalesce(max(position), 0) + 1 FROM tasks)`
	if t.Schedule != "" || t.Guard != "" {
		place = `(SELECT coalesce(min(position), 1) - 1 FROM tasks)`
	}
	for range 5 {
		t.ID = newID()
		err = s.db.QueryRow(`INSERT INTO tasks (id, issue, source, base, text, gates, wants_pr, state, created_at, proposal, machine, plan, issue_read, start_mode, after_tasks, schedule, guard, report_only, investigates, chat, placed, position)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, `+place+`) RETURNING position`,
			t.ID, t.Issue, t.Source, t.Base, t.Text, string(g), t.WantsPR, t.State, stamp(t.Created), t.Proposal, t.Machine, t.Plan, t.IssueRead,
			t.Start, idList(t.After), t.Schedule, t.Guard, t.ReportOnly, trackedJSON(t.Investigates), t.Chat, t.Placed).Scan(&t.Position)
		if err == nil || !isUnique(err) {
			break
		}
	}
	return t, err
}

// Claim takes the oldest queued task that runs on kamar's server and marks it running in this process, or reports
// there is none.
func (s *Store) Claim() (Task, bool, error) { return s.claim(ServerMachine, "", os.Getpid(), nil) }

// ClaimFor takes the oldest queued task that runs on the computer called machine, or that any may run when it is its
// turn, and marks it running there, by the paired device worker, or reports there is none. A task of still, which the
// worker still runs, as when kamar queued it again after its computer stopped answering, waits for that run to end, so
// that its end is not taken for the new run's.
func (s *Store) ClaimFor(machine, worker string, still ...string) (Task, bool, error) {
	return s.claim(machine, worker, 0, still)
}

// Renew records that the device worker still runs the tasks of ids, and returns those of them it no longer has to:
// the ones that ended, someone asked to stop, or another device runs.
func (s *Store) Renew(worker string, ids []string) (stop []string, err error) {
	now := stamp(time.Now())
	for _, id := range ids {
		res, err := s.db.Exec(`UPDATE tasks SET lease = ? WHERE id = ? AND worker = ? AND state = ?`, now, id, worker, Running)
		n, err := rows(res, err)
		if err != nil {
			return nil, err
		}
		asked, _ := s.StopAsked(id)
		if n == 0 || asked {
			stop = append(stop, id)
		}
	}
	return stop, nil
}

// Lapse takes back the tasks running on a computer that has not said it still runs them for longer than after, as
// when it was turned off, and returns how many. A task whose agent left a session goes back to the queue on the same
// computer, to go on in that session when it answers again, told so by ComputerBack; once a round: one cut again
// before it ends, or with no session to go on in, fails, saying which computer it was and since when it said nothing.
func (s *Store) Lapse(after time.Duration) (int, error) {
	before := stamp(time.Now().Add(-after))
	type lapsed struct {
		id, machine, lease string
		moving, again      bool
	}
	// A task goes on only when its report has a session for its agent to go on in there, and kamar did not already have
	// it go on in the round that runs: the one kamar started told ComputerBack, or the one cut before it when the run
	// that went on said nothing of how it goes, which wentOn marks in the report kamar queued until the run sends its
	// own. The sessions of another computer, and of the rounds before a new agent, NewAgent.After of them, are not there.
	gone, err := many(s.db, `SELECT id, machine, lease, moving, CASE WHEN NOT json_valid(report) THEN 0 ELSE json_type(report, '$.`+wentOn+`') IS NULL
			AND ran_on IN ('', machine) AND EXISTS (SELECT 1 FROM json_each(report, '$.Rounds')
				WHERE key >= COALESCE(json_extract(report, '$.NewAgent.After'), 0) AND COALESCE(json_extract(value, '$.Agent.SessionID'), '') != '')
			AND (reply != ? OR (COALESCE(json_extract(report, '$.Rounds[#-1].Told'), '') != ?
				AND EXISTS (SELECT 1 FROM json_each(report, '$.Rounds') WHERE json_extract(value, '$.Told') = ?))) END
		FROM tasks WHERE state = ? AND worker != '' AND lease < ?`, func(row scanner) (lapsed, error) {
		var l lapsed
		return l, row.Scan(&l.id, &l.machine, &l.lease, &l.moving, &l.again)
	}, ComputerBack, ComputerBack, ComputerBack, Running, before)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, l := range gone {
		now := stamp(time.Now())
		if l.moving {
			if ok, err := requeueMoved(s.db, l.id, nil); err != nil {
				return n, err
			} else if ok {
				n++
			}
			continue
		}
		if l.again {
			k, err := s.requeueLapsed(l.id, before, now)
			if err != nil {
				return n, err
			}
			n += k
			continue
		}
		why := fmt.Sprintf("the computer running it, %s, stopped answering at %s", l.machine, l.lease)
		res, err := s.db.Exec(`UPDATE tasks SET state = ?, error = ?, finished_at = ?, stopped = `+kamarStop+`, `+worked+`,
			report = CASE WHEN json_valid(report) THEN json_remove(report, '$.`+wentOn+`') ELSE report END, `+keepsWorktree+`
			WHERE id = ? AND state = ? AND worker != '' AND lease < ?`, Failed, why, now, PartWorker, now, why, now, l.id, Running, before)
		k, err := rows(res, err)
		if err != nil {
			return n, err
		}
		n += int(k)
	}
	return n, nil
}

// ComputerBack is what kamar tells a task's agent as it goes on after the computer running it stopped answering.
const ComputerBack = "Kamar: the computer running you stopped answering before your last run finished, and it answers again. " +
	"Go on with what you were doing, from where you were, and end as you were asked to."

// wentOn marks the report of a task kamar queued again after its computer stopped answering, until the run that goes
// on sends a report of its own, which has no such field.
const wentOn = "KamarWentOn"

// requeueLapsed queues again, on its computer, a running task whose computer stopped answering, for kamar, not a
// person, to have it go on, and reports whether it was still so.
func (s *Store) requeueLapsed(id, before, now string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE tasks SET state = ?, reply = ?, error = '', stop_asked = '', stopped = '', finished_at = '', lease = '', `+worked+`,
		report = json_set(report, '$.`+wentOn+`', json_array_length(report, '$.Rounds')), `+toNext+`
		WHERE id = ? AND state = ? AND worker != '' AND lease < ?`, Queued, ComputerBack, now, id, Running, before)
	k, err := rows(res, err)
	if err != nil || k == 0 {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO task_replies (task, after, by, at) VALUES (?, ?, ?, ?)`, id, Running, ByKamar, now); err != nil {
		return 0, err
	}
	return 1, tx.Commit()
}

// Mine reports whether a running task is run by the device worker, so that only that device records how it goes.
func (s *Store) Mine(id, worker string) bool {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM tasks WHERE id = ? AND worker = ? AND state = ?`, id, worker, Running).Scan(&n)
	return err == nil && n == 1
}

// Begin starts a task of the backlog: it queues it to run where machine says, kamar's server when empty.
func (s *Store) Begin(id, machine string) error {
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, machine = ?, placed = 1 WHERE id = ? AND state = ?`, Queued, machine, id, Backlog)
	if n, err := rows(res, err); err != nil || n > 0 {
		return err
	}
	var state State
	err = s.db.QueryRow(`SELECT state FROM tasks WHERE id = ?`, id).Scan(&state)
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
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, started_at = ?, pid = ?, `+firstStart+` WHERE id = ? AND state = ?`,
		Running, now, os.Getpid(), now, id, Queued)
	return affected(res, err, fmt.Errorf("task %s is not queued", id))
}

// Finish records how a running task ended and its report.
// One that was stopped for the user to move it goes back to the queue on the computer they moved it to instead.
func (s *Store) Finish(id string, state State, report json.RawMessage, failure string) error {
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
	return tx.Commit()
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
	if err := keepPlace(s.db, id, report); err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE tasks SET report = ? WHERE id = ? AND state = ?`, string(report), id, Running)
	return affected(res, err, fmt.Errorf("task %s is not running", id))
}

// Answer has a task that ended short go on with what the user says: the answer to its agent's question, or how to go
// on. The task is queued again, to run where it ran before, as the same agent's next step, and a publishing it waited
// for is dropped: its run publishes it, if it ends so. A task that has not ended cannot.
func (s *Store) Answer(id, reply string) error { return s.goOn(id, reply, ByUser) }

// GoOnForKamar is Answer when kamar itself, not the user, has the task go on, as with what failed in its pull
// request's CI.
func (s *Store) GoOnForKamar(id, reply string) error { return s.goOn(id, reply, ByKamar) }

func (s *Store) goOn(id, reply, by string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state State
	err = tx.QueryRow(`SELECT state FROM tasks WHERE id = ?`, id).Scan(&state)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	case err != nil:
		return err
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
	if _, err := tx.Exec(`INSERT INTO task_replies (task, after, by, at) VALUES (?, ?, ?, ?)`, id, state, by, stamp(time.Now())); err != nil {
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

// EndedShortWith returns the tasks with a pull request that ended without being done, waiting for an answer, needing a
// person, not done or failed, with a round in their report that what kamar or the user told started with prefix,
// oldest first. Which round it was is the caller's to read.
func (s *Store) EndedShortWith(prefix string) ([]Task, error) {
	// The report is read as JSON, whoever wrote it and however it is spaced.
	return many(s.db, `SELECT `+columns+` FROM tasks WHERE state IN (?, ?, ?, ?) AND pr_number != 0 AND json_valid(report)
		AND EXISTS (SELECT 1 FROM json_each(report, '$.Rounds') WHERE substr(COALESCE(json_extract(value, '$.Told'), ''), 1, ?) = ?)
		ORDER BY created_at, rowid`, scan, Waiting, NeedsHuman, NotDone, Failed, len(prefix), prefix)
}

// NeedingPersonWithPull returns the tasks with a pull request that need a person, oldest first.
func (s *Store) NeedingPersonWithPull() ([]Task, error) {
	return many(s.db, `SELECT `+columns+` FROM tasks WHERE state = ? AND pr_number != 0 ORDER BY created_at, rowid`, scan, NeedsHuman)
}

// Settle has a task that ended in state from without being done be done, with report, as when the pull request its
// last round was to bring up to date was merged while it ran: nobody has to look at it. It reports whether the task
// was still so.
func (s *Store) Settle(id string, from State, report json.RawMessage) (bool, error) {
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, report = ?, error = '', stopped = '', finished_at = ? WHERE id = ? AND state = ?`,
		Done, string(report), stamp(time.Now()), id, from)
	n, err := rows(res, err)
	return n > 0, err
}

// Leave has a task that ended in state from without being done need a person for why, with report, as when the pull
// request its last round fixed was merged while it ran and what the round did is in no pull request. It reports
// whether the task was still so.
func (s *Store) Leave(id string, from State, report json.RawMessage, why string) (bool, error) {
	now := stamp(time.Now())
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, report = ?, error = ?, finished_at = ?, stopped = `+kamarStop+` WHERE id = ? AND state = ?`,
		NeedsHuman, string(report), why, now, PartPull, now, why, id, from)
	n, err := rows(res, err)
	return n > 0, err
}

// QueuedWith returns the queued tasks whose reply starts with prefix, oldest first.
func (s *Store) QueuedWith(prefix string) ([]Task, error) {
	return many(s.db, `SELECT `+columns+` FROM tasks WHERE state = ? AND substr(reply, 1, ?) = ? ORDER BY created_at, rowid`, scan,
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

// SetPR records the pull request a task got.
func (s *Store) SetPR(id string, number int, url string) error {
	res, err := s.db.Exec(`UPDATE tasks SET pr_number = ?, pr_url = ? WHERE id = ?`, number, url, id)
	return affected(res, err, ErrNotFound)
}

// Cancel takes a queued task out of the queue, asks the kamar that runs a running one to stop it, or drops one that
// waits for a person, as Drop does, and reports whether the task is stopping rather than cancelled already; the task
// keeps who stopped it, now, and why. A task that has ended cannot be cancelled.
func (s *Store) Cancel(id string, by Stop) (stopping bool, err error) {
	at := time.Now()
	now, stop := stamp(at), by.json(at)
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, finished_at = ?, stopped = ?, `+keepsWorktree+` WHERE id = ? AND state IN (?, ?)`, Cancelled, now, stop, id, Queued, Backlog)
	if n, err := rows(res, err); err != nil || n > 0 {
		return false, err
	}
	res, err = s.db.Exec(`UPDATE tasks SET stop_asked = ?, stopped = ?, moving = 0 WHERE id = ? AND state = ?`, now, stop, id, Running)
	if n, err := rows(res, err); err != nil || n > 0 {
		return n > 0, err
	}
	if n, err := rows(s.drop(id, now, stop)); err != nil || n > 0 {
		return false, err
	}
	var state State
	err = s.db.QueryRow(`SELECT state FROM tasks WHERE id = ?`, id).Scan(&state)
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
	return affected(res, err, fmt.Errorf("task %s does not wait for a person", id))
}

func (s *Store) drop(id, now, stop string) (sql.Result, error) {
	return s.db.Exec(`UPDATE tasks SET state = ?, finished_at = ?, stopped = ? WHERE id = ? AND state IN (?, ?)`,
		Cancelled, now, stop, id, Waiting, NeedsHuman)
}

// StopAsked reports whether someone asked to stop a task.
func (s *Store) StopAsked(id string) (bool, error) {
	var asked string
	err := s.db.QueryRow(`SELECT stop_asked FROM tasks WHERE id = ?`, id).Scan(&asked)
	return asked != "", err
}

// Abandon marks failed the tasks left running by a kamar that stopped without finishing them, those whose process
// alive says is gone, and returns how many.
func (s *Store) Abandon(why string, alive func(pid int) bool) (int, error) {
	rows, err := s.db.Query(`SELECT id, pid FROM tasks WHERE state = ? AND worker = ''`, Running)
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
	}
	return len(gone), nil
}

// Get returns a task by its id, or by the start of it when only one task's id starts so.
func (s *Store) Get(id string) (Task, error) {
	rows, err := s.db.Query(`SELECT `+columns+` FROM tasks WHERE id LIKE ? ESCAPE '\' LIMIT 2`, likePrefix(id))
	if err != nil {
		return Task{}, err
	}
	defer rows.Close()
	var found []Task
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return Task{}, err
		}
		found = append(found, t)
	}
	switch {
	case rows.Err() != nil:
		return Task{}, rows.Err()
	case len(found) == 0 || id == "":
		return Task{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	case len(found) > 1:
		return Task{}, fmt.Errorf("more than one task starts with %s", id)
	}
	return found[0], nil
}

// ForIssue returns the latest task of a Linear issue, and whether it has one.
func (s *Store) ForIssue(issue string) (Task, bool, error) {
	t, err := scan(s.db.QueryRow(`SELECT `+columns+` FROM tasks WHERE issue = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, issue))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, false, nil
	}
	return t, err == nil, err
}

// List returns the latest tasks, newest first.
func (s *Store) List(limit int) ([]Task, error) {
	return s.tasks(`SELECT `+columns+` FROM tasks ORDER BY created_at DESC, rowid DESC LIMIT ?`, limit)
}

// TasksOfChat are the tasks the agent of the conversation chat made, the latest first.
func (s *Store) TasksOfChat(chat string) ([]Task, error) {
	if chat == "" {
		return nil, nil
	}
	return s.tasks(`SELECT `+columns+` FROM tasks WHERE chat = ? ORDER BY created_at DESC, rowid DESC`, chat)
}

func (s *Store) tasks(query string, args ...any) ([]Task, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// Happening returns the tasks that run or wait now and those that finished from since on, the newest first. It may
// also return a few that finished a moment before since: who reads them compares the times.
func (s *Store) Happening(since time.Time, limit int) ([]Task, error) {
	rows, err := s.db.Query(`SELECT `+columns+` FROM tasks WHERE state IN (?, ?) OR finished_at >= ?
		ORDER BY created_at DESC, rowid DESC LIMIT ?`, Running, Queued, fromStamp(since), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// fromStamp is the stamp a column compares with to keep what happened from since on, a second early so that a stamp
// written with fractions of a second is not left out.
func fromStamp(since time.Time) string { return stamp(since.Truncate(time.Second).Add(-time.Second)) }

// Running returns the tasks running now, on kamar's server or on any computer, oldest first.
func (s *Store) Running() ([]Task, error) {
	rows, err := s.db.Query(`SELECT `+columns+` FROM tasks WHERE state = ? ORDER BY started_at, rowid`, Running)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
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

// SetUsageOf keeps the plan's usage of the account of the tasks on the computer called machine, kamar's server when
// empty, read at at. A usage the plan's limit reported, which may know only the window that is full, keeps what the
// store had of the other, unless that was another account's.
func (s *Store) SetUsageOf(machine string, u agent.Usage, at time.Time) error {
	a, err := s.ChatAccountOf(machine)
	if err != nil {
		return err
	}
	whose := a.State.Tasks.Email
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

// Usage is the plan's usage as the latest run reported it, and when; zero before any run.
func (s *Store) Usage() (agent.Usage, time.Time, error) {
	u, at, err := s.keptUsage()
	return u.Usage, at, err
}

// UsageAccount is whose plan Usage is of, empty while kamar does not know: a computer says whose the account of its
// tasks is only when its conversations have another.
func (s *Store) UsageAccount() (string, error) {
	u, _, err := s.keptUsage()
	return u.Account, err
}

func (s *Store) keptUsage() (keptUsage, time.Time, error) {
	var data, at string
	err := s.db.QueryRow(`SELECT usage, updated_at FROM usage`).Scan(&data, &at)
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
	rows, err := s.db.Query(`SELECT at, usd, tokens, seconds FROM usage_reads WHERE at >= ? ORDER BY at`, stamp(since))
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

const columns = `id, issue, source, base, text, gates, wants_pr, state, report, pr_number, pr_url, error, created_at, started_at, finished_at, stop_asked, proposal, machine, worker, lease, reply, publish, first_started_at, worked, plan, issue_read, stopped, start_mode, after_tasks, position, demoted, schedule, guard, report_only, investigates, chat, placed, next_machine, moving, ran_on`

type scanner interface{ Scan(...any) error }

func scan(row scanner) (Task, error) {
	var t Task
	var g, report, created, started, finished, stop, lease, publish, first, stopped, after, demoted, investigates string
	var secs int64
	if err := row.Scan(&t.ID, &t.Issue, &t.Source, &t.Base, &t.Text, &g, &t.WantsPR, &t.State, &report, &t.PRNumber, &t.PRURL, &t.Error,
		&created, &started, &finished, &stop, &t.Proposal, &t.Machine, &t.Worker, &lease, &t.Reply, &publish, &first, &secs, &t.Plan, &t.IssueRead, &stopped,
		&t.Start, &after, &t.Position, &demoted, &t.Schedule, &t.Guard, &t.ReportOnly, &investigates, &t.Chat, &t.Placed, &t.Next, &t.Moving, &t.RanOn); err != nil {
		return t, err
	}
	if investigates != "" {
		var e TrackedError
		if json.Unmarshal([]byte(investigates), &e) == nil {
			t.Investigates = &e
		}
	}
	_ = json.Unmarshal([]byte(after), &t.After)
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

// Delete removes a task that does not run nor wait to run.
func (s *Store) Delete(id string) error {
	res, err := s.db.Exec(`DELETE FROM tasks WHERE id = ? AND state NOT IN (?, ?, ?)`, id, Queued, Running, Waiting)
	if err := affected(res, err, fmt.Errorf("%w: stop it before removing it", ErrBusy)); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM live_changes WHERE task = ?`, id); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM follows WHERE kind IN (?, ?) AND target = ?`, FollowTask, FollowSkip, id)
	return err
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
	err := s.db.QueryRow(`SELECT delivered FROM task_messages WHERE seq = ? AND sender = 'kamar'`, seq).Scan(&delivered)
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
	return many(s.db, `SELECT seq, text, at, delivered, sender FROM task_messages WHERE task = ? ORDER BY seq`, func(row scanner) (TaskMessage, error) {
		var m TaskMessage
		var at, delivered string
		err := row.Scan(&m.Seq, &m.Text, &at, &delivered, &m.Sender)
		m.At, m.Delivered = parse(at), parse(delivered)
		return m, err
	}, id)
}
