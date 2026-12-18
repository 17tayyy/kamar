
ALTER TABLE tasks ADD COLUMN proposal TEXT NOT NULL DEFAULT '';
CREATE TABLE conversations (
	id         TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	digest     TEXT NOT NULL DEFAULT '',
	title      TEXT NOT NULL DEFAULT '',
	session    TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX conversations_digest ON conversations(kind, digest, created_at);
CREATE TABLE messages (
	conversation TEXT NOT NULL REFERENCES conversations(id),
	seq          INTEGER NOT NULL,
	role         TEXT NOT NULL,
	text         TEXT NOT NULL,
	at           TEXT NOT NULL,
	PRIMARY KEY (conversation, seq)
);
CREATE TABLE proposals (
	id           TEXT PRIMARY KEY,
	conversation TEXT NOT NULL DEFAULT '',
	why          TEXT NOT NULL DEFAULT '',
	items        TEXT NOT NULL,
	state        TEXT NOT NULL,
	created_at   TEXT NOT NULL,
	decided_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX proposals_conversation ON proposals(conversation, created_at);