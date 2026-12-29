-- The short name Claude gives each note, in a few words, for the lists and the graph of the brain. The note does not have
-- it. seq is the version of the note it was given for, whose text says whether the note changed so much since that it needs
-- another, and sha the last version that was looked at. One with no name could not be given one, tries times.
CREATE TABLE note_names (
	path  TEXT PRIMARY KEY,
	name  TEXT NOT NULL,
	seq   INTEGER NOT NULL,
	sha   TEXT NOT NULL,
	tries INTEGER NOT NULL DEFAULT 0,
	at    TEXT NOT NULL
);
