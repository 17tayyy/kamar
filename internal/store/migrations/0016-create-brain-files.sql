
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
CREATE INDEX brain_history_path ON brain_history(path, seq);