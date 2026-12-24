-- What each version of a note in brain_history says without its text: its title, and the marks that tell whether its text
-- changed, for the brain's page to say the day of a note and where it comes from. It is all worked out from
-- brain_history, a version once: a step that empties it has kamar work it out again.
CREATE TABLE note_versions (
	seq     INTEGER PRIMARY KEY,
	path    TEXT NOT NULL,
	sha     TEXT NOT NULL,
	at      TEXT NOT NULL,
	machine TEXT NOT NULL,
	op      TEXT NOT NULL,
	title   TEXT NOT NULL,
	text    TEXT NOT NULL,
	bare    TEXT NOT NULL
);
-- The reads of a note by its path, to count them for one note.
CREATE INDEX note_reads_path ON note_reads(path);
