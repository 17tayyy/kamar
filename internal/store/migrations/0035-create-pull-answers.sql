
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
);