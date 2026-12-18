
ALTER TABLE tasks ADD COLUMN first_started_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN worked INTEGER NOT NULL DEFAULT 0;
CREATE TABLE task_replies (
	seq   INTEGER PRIMARY KEY AUTOINCREMENT,
	task  TEXT NOT NULL,
	after TEXT NOT NULL,
	by    TEXT NOT NULL,
	at    TEXT NOT NULL
);
CREATE INDEX task_replies_task ON task_replies(task, seq);