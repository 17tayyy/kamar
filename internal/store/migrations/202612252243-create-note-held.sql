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

-- What was said before this, as far as its history tells. It holds from when it was said, and again from when it last did
-- after being undone, until the note is as it was before it, and goes along each time an operation, or a computer, takes the
-- note elsewhere: to the file of its name among those made, or to the only one. What the user taught ends with its note.
-- Something else said of the note does not end it, as it holds again once that is undone: of two, the last one counts. One
-- that ended held until then at most, whatever its note says after: the user may have decided otherwise with no word of it
-- in the note.
WITH RECURSIVE
removed AS MATERIALIZED (
	SELECT seq, op, at, machine, substr(path, length(rtrim(path, replace(path, '/', ''))) + 1) AS name FROM brain_history WHERE sha = ''
),
made AS MATERIALIZED (
	SELECT seq, path, op, at, machine, substr(path, length(rtrim(path, replace(path, '/', ''))) + 1) AS name FROM brain_history
	WHERE sha != '' AND base = '' AND path != 'MEMORY.md' AND path NOT LIKE '%/MEMORY.md'
),
moves (gone, seq, path) AS MATERIALIZED (
	SELECT r.seq, MIN(m.seq), m.path FROM removed r JOIN made m ON m.op = r.op WHERE r.op LIKE '%:%' AND m.name = r.name GROUP BY r.seq
	UNION ALL
	SELECT r.seq, MIN(m.seq), m.path FROM removed r JOIN made m ON m.op = r.op WHERE r.op LIKE '%:%' GROUP BY r.seq HAVING SUM(m.name = r.name) = 0 AND COUNT(*) = 1
	UNION ALL
	SELECT r.seq, m.seq, m.path FROM removed r JOIN made m ON m.seq = r.seq - 1 WHERE r.op = 'remove' AND m.op = 'push' AND m.at = r.at AND m.machine = r.machine
),
said (words, path, seq) AS (
	SELECT id, origin, COALESCE((SELECT MIN(seq) FROM brain_history h WHERE h.path = w.origin AND h.op = w.op), said_seq) FROM note_words w
	UNION
	SELECT w.id, h.path, h.seq FROM note_words w JOIN brain_history h ON h.seq = w.said_seq
),
spans (words, path, from_seq, to_seq, before_sha) AS (
	SELECT s.words, s.path, s.seq, (SELECT MIN(h.seq) FROM brain_history h WHERE h.path = s.path AND h.seq > s.seq
		AND (h.sha = w.before_sha OR h.sha = '' AND h.seq IN (SELECT gone FROM moves))), w.before_sha
	FROM said s JOIN note_words w ON w.id = s.words
	UNION
	SELECT s.words, m.path, m.seq, (SELECT MIN(h.seq) FROM brain_history h WHERE h.path = m.path AND h.seq > m.seq
		AND (h.sha = s.before_sha OR h.sha = '' AND h.seq IN (SELECT gone FROM moves))), s.before_sha
	FROM spans s JOIN moves m ON m.gone = s.to_seq JOIN brain_history made ON made.seq = m.seq WHERE made.sha != s.before_sha
)
INSERT INTO note_held (words, path, from_seq, to_seq)
SELECT words, path, from_seq, CASE ended WHEN '' THEN COALESCE(to_seq, CASE path WHEN is_at THEN 0 ELSE last END, 0) ELSE MIN(COALESCE(to_seq, last), last) END
FROM (
	SELECT s.words, s.path, s.from_seq, s.to_seq, w.ended, w.path AS is_at,
		(SELECT MAX(seq) FROM brain_history h WHERE h.path = s.path AND (w.ended = '' OR h.at <= w.ended)) AS last
	FROM spans s JOIN note_words w ON w.id = s.words
) WHERE ended = '' OR last > from_seq;
-- One whose way here the history does not tell holds at least where its note is now.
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
