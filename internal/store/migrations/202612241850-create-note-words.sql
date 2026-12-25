-- What the user said of a note of the brain, which holds over what any agent writes: their words correcting it, with how
-- its rewriting goes, or that they had it forgotten. path follows the note where it goes, and origin is where it was. A
-- row lives while ended is empty, one for each note; replaces is the one it took the place of, which lives again when it
-- is undone. before is the note as it was, lead_sha the version with the words in front, and sha and seq the last version
-- kamar wrote of it. rev grows with each change.
CREATE TABLE note_words (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	path       TEXT NOT NULL,
	origin     TEXT NOT NULL,
	kind       TEXT NOT NULL,
	said       TEXT NOT NULL DEFAULT '',
	at         TEXT NOT NULL,
	state      TEXT NOT NULL DEFAULT '',
	tries      INTEGER NOT NULL DEFAULT 0,
	next_at    TEXT NOT NULL DEFAULT '',
	why        TEXT NOT NULL DEFAULT '',
	before     BLOB NOT NULL,
	before_sha TEXT NOT NULL,
	lead_sha   TEXT NOT NULL DEFAULT '',
	sha        TEXT NOT NULL DEFAULT '',
	op         TEXT NOT NULL,
	said_seq   INTEGER NOT NULL DEFAULT 0,
	seq        INTEGER NOT NULL DEFAULT 0,
	links      TEXT NOT NULL DEFAULT '',
	replaces   INTEGER NOT NULL DEFAULT 0,
	ended      TEXT NOT NULL DEFAULT '',
	rev        INTEGER NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX note_words_live ON note_words (path) WHERE ended = '';
-- The latest version of the brain when each task was last given it.
CREATE TABLE brain_given (
	task TEXT PRIMARY KEY,
	seq  INTEGER NOT NULL
);
