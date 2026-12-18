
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
);