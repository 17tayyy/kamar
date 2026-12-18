
CREATE TABLE IF NOT EXISTS task_messages (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	task      TEXT NOT NULL,
	text      TEXT NOT NULL,
	at        TEXT NOT NULL,
	delivered TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS task_messages_task ON task_messages(task, seq);