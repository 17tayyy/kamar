
CREATE TABLE chats (
	id         TEXT PRIMARY KEY,
	title      TEXT NOT NULL DEFAULT '',
	machine    TEXT NOT NULL DEFAULT '',
	device     TEXT NOT NULL DEFAULT '',
	repo       TEXT NOT NULL DEFAULT '',
	model      TEXT NOT NULL DEFAULT '',
	permission TEXT NOT NULL DEFAULT '',
	session    TEXT NOT NULL DEFAULT '',
	state      TEXT NOT NULL,
	running    INTEGER NOT NULL DEFAULT 0,
	lost       INTEGER NOT NULL DEFAULT 0,
	follows    TEXT NOT NULL DEFAULT '',
	cost       REAL NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX chats_updated ON chats(updated_at);
CREATE INDEX chats_running ON chats(running, device);
CREATE TABLE chat_events (
	chat TEXT NOT NULL,
	seq  INTEGER NOT NULL,
	kind TEXT NOT NULL,
	data TEXT NOT NULL,
	at   TEXT NOT NULL,
	PRIMARY KEY (chat, seq)
);
CREATE TABLE chat_commands (
	seq        INTEGER PRIMARY KEY AUTOINCREMENT,
	chat       TEXT NOT NULL,
	device     TEXT NOT NULL,
	kind       TEXT NOT NULL,
	data       TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	delivered  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX chat_commands_device ON chat_commands(device, delivered, seq);
CREATE INDEX chat_commands_chat ON chat_commands(chat, kind, delivered);