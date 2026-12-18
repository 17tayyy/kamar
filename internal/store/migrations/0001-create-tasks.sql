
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
);