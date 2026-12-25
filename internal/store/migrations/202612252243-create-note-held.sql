-- From which version of a note on, and until which one, which is not of them, each of the things the user said of it held:
-- to_seq is 0 while it still does. path is where the note was meanwhile, so that one that moves has a row for each place.
CREATE TABLE note_held (
	words    INTEGER NOT NULL,
	path     TEXT NOT NULL,
	from_seq INTEGER NOT NULL,
	to_seq   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX note_held_path ON note_held (path, from_seq);
CREATE INDEX note_held_words ON note_held (words, to_seq);

-- What was said before this, as far as its history tells. Where the note was when it was said, until it left there, it was
-- undone or something else was said of it; and where it is now, when that is another place.
INSERT INTO note_held (words, path, from_seq, to_seq)
SELECT id, origin, first, COALESCE((SELECT MIN(seq) FROM (
		SELECT seq FROM brain_history h WHERE h.path = w.origin AND h.seq > w.first AND (h.sha = '' OR h.sha = w.before_sha)
		UNION ALL SELECT said_seq FROM note_words n WHERE n.replaces = w.id AND n.said_seq > w.first)),
	CASE WHEN ended = '' AND path = origin THEN 0 ELSE (SELECT MAX(seq) FROM brain_history h WHERE h.path = w.origin) END, 0)
FROM (SELECT *, COALESCE((SELECT MIN(seq) FROM brain_history h WHERE h.path = note_words.origin AND h.op = note_words.op), said_seq) AS first
	FROM note_words) w;
INSERT INTO note_held (words, path, from_seq)
SELECT id, path, CASE path WHEN origin THEN said_seq ELSE COALESCE((SELECT MIN(seq) FROM brain_history h
	WHERE h.path = w.path AND h.seq >= w.said_seq AND h.sha != ''), said_seq) END
FROM note_words w WHERE ended = '' AND NOT EXISTS (SELECT 1 FROM note_held n WHERE n.words = w.id AND n.to_seq = 0);

CREATE TRIGGER note_words_said AFTER INSERT ON note_words WHEN NEW.ended = '' BEGIN
	INSERT INTO note_held (words, path, from_seq) VALUES (NEW.id, NEW.path, NEW.said_seq);
END;

-- They end, hold again or go with their note as of the last version of it, which is written before.
CREATE TRIGGER note_words_held AFTER UPDATE OF ended, path ON note_words WHEN OLD.ended != NEW.ended OR OLD.path != NEW.path BEGIN
	UPDATE note_held SET to_seq = COALESCE((SELECT MAX(seq) FROM brain_history WHERE path = OLD.path), 1) WHERE words = OLD.id AND to_seq = 0;
	INSERT INTO note_held (words, path, from_seq)
	SELECT NEW.id, NEW.path, COALESCE((SELECT MAX(seq) FROM brain_history WHERE path = NEW.path), 0) WHERE NEW.ended = '';
END;
