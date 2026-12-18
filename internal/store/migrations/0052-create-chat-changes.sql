
CREATE TABLE chat_changes (
	chat TEXT NOT NULL,
	seq  INTEGER NOT NULL,
	data TEXT NOT NULL,
	at   TEXT NOT NULL,
	PRIMARY KEY (chat, seq)
);
CREATE INDEX chats_session ON chats(session);
ALTER TABLE tasks ADD COLUMN chat TEXT NOT NULL DEFAULT '';
CREATE INDEX tasks_chat ON tasks(chat);