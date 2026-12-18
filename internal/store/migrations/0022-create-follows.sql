
CREATE TABLE follows (
	session    TEXT NOT NULL,
	kind       TEXT NOT NULL,
	target     TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (session, kind, target)
);
CREATE INDEX follows_target ON follows(kind, target);