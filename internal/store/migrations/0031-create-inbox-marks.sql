
CREATE TABLE inbox_marks (
	key  TEXT PRIMARY KEY,
	read INTEGER NOT NULL DEFAULT 0,
	gone INTEGER NOT NULL DEFAULT 0,
	at   TEXT NOT NULL
);
CREATE INDEX inbox_marks_at ON inbox_marks(at);