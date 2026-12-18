
CREATE TABLE session_messages (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	session   TEXT NOT NULL,
	message   INTEGER NOT NULL,
	text      TEXT NOT NULL,
	delivered TEXT NOT NULL DEFAULT ''
);
CREATE INDEX session_messages_session ON session_messages(session, seq);
CREATE TABLE cached (
	key   TEXT PRIMARY KEY,
	value BLOB NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	at    TEXT NOT NULL
);