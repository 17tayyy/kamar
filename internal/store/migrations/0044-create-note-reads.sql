
CREATE TABLE note_reads (
	seq      INTEGER PRIMARY KEY AUTOINCREMENT,
	at       TEXT NOT NULL,
	path     TEXT NOT NULL,
	via      TEXT NOT NULL,
	prompted INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX note_reads_at ON note_reads(at);