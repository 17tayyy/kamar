-- How many lines the worktree of a running task adds and removes, for the board to say without reading its diffs.
ALTER TABLE live_changes ADD COLUMN additions INTEGER NOT NULL DEFAULT 0;
ALTER TABLE live_changes ADD COLUMN deletions INTEGER NOT NULL DEFAULT 0;
UPDATE live_changes SET
	additions = (SELECT COALESCE(SUM(json_extract(data, f.fullkey || '.additions')), 0) FROM json_each(data, '$.files') f),
	deletions = (SELECT COALESCE(SUM(json_extract(data, f.fullkey || '.deletions')), 0) FROM json_each(data, '$.files') f)
WHERE json_valid(data);
