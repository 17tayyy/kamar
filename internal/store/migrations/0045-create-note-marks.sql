
CREATE TABLE note_marks (
	seq  INTEGER PRIMARY KEY AUTOINCREMENT,
	task TEXT NOT NULL,
	at   TEXT NOT NULL,
	path TEXT NOT NULL,
	kind TEXT NOT NULL,
	why  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX note_marks_task ON note_marks(task);