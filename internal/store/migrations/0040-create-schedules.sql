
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
ALTER TABLE tasks ADD COLUMN schedule TEXT NOT NULL DEFAULT '';