
CREATE TABLE chat_accounts (
	machine  TEXT PRIMARY KEY,
	named    INTEGER NOT NULL DEFAULT 0,
	folder   TEXT NOT NULL DEFAULT '',
	state    TEXT NOT NULL DEFAULT '',
	usage    TEXT NOT NULL DEFAULT '',
	usage_at TEXT NOT NULL DEFAULT ''
);