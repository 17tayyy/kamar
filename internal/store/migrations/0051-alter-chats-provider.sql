
ALTER TABLE chats ADD COLUMN provider TEXT NOT NULL DEFAULT 'claude';
ALTER TABLE chats ADD COLUMN worktree INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chats ADD COLUMN base TEXT NOT NULL DEFAULT '';
ALTER TABLE chats ADD COLUMN worktree_left TEXT NOT NULL DEFAULT '';
ALTER TABLE chats ADD COLUMN queue_held INTEGER NOT NULL DEFAULT 0;
UPDATE chats SET worktree = 1 WHERE repo != '' AND repo NOT LIKE '/%';
CREATE TABLE chat_queue (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	chat       TEXT NOT NULL,
	text       TEXT NOT NULL,
	files      TEXT NOT NULL DEFAULT '',
	data       TEXT NOT NULL DEFAULT '',
	now        INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX chat_queue_chat ON chat_queue(chat, id);