CREATE TABLE pages (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	chat TEXT NOT NULL DEFAULT '',
	task TEXT NOT NULL DEFAULT '',
	version INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE page_files (
	page TEXT NOT NULL,
	version INTEGER NOT NULL,
	path TEXT NOT NULL,
	data BLOB NOT NULL,
	PRIMARY KEY (page, version, path)
);
CREATE TABLE page_comments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	page TEXT NOT NULL,
	version INTEGER NOT NULL,
	spot TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX page_comments_page ON page_comments (page, id);
