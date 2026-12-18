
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
CREATE INDEX merge_checks_machine ON merge_checks(machine, done);