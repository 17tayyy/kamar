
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
);