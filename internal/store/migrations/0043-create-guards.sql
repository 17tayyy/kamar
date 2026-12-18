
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
ALTER TABLE tasks ADD COLUMN guard TEXT NOT NULL DEFAULT '';