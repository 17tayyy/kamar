-- What the report of each task that ended says of its work, for who sums many of them not to read whole reports: whether
-- its first round was approved, why each round was needed, the first line of what the user asked in it and what each part
-- cost, as store.Measure has it.
CREATE TABLE task_measures (
	task    TEXT PRIMARY KEY,
	measure TEXT NOT NULL
);
-- What the pull request of a task lacked to go in on its own as kamar saw it merged: code is the first of its conditions
-- it did not meet, 'off' where its repository merges none on its own, or empty when it lacked nothing.
CREATE TABLE merge_misses (
	repo   TEXT NOT NULL,
	number INTEGER NOT NULL,
	task   TEXT NOT NULL,
	code   TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	at     TEXT NOT NULL,
	PRIMARY KEY (repo, number)
);
CREATE INDEX merge_misses_task ON merge_misses (task);
-- What kamar decided on its own of a pull request was kept as the user's: it is kamar's, unless the user added to it.
UPDATE task_replies SET by = 'kamar' WHERE by = 'user' AND round > 0 AND EXISTS (
	SELECT 1 FROM (
		SELECT CASE WHEN json_valid(t.report) THEN json_extract(t.report, '$.Rounds[' || (task_replies.round - 1) || '].Told') END AS told
		FROM tasks t WHERE t.id = task_replies.task
	) WHERE told LIKE 'On reviewing the pull request, kamar found %' AND instr(told, 'The user also says:') = 0
);
UPDATE task_messages SET sender = 'kamar' WHERE sender = '' AND text LIKE 'On reviewing the pull request, kamar found %';
