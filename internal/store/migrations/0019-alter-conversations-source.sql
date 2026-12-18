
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
CREATE INDEX session_turns_machine ON session_turns(machine, state);