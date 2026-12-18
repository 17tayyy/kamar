
CREATE TABLE usage_reads (
	at      TEXT NOT NULL,
	usd     REAL NOT NULL DEFAULT 0,
	tokens  TEXT NOT NULL DEFAULT '{}',
	seconds INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX usage_reads_at ON usage_reads(at);