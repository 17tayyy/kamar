ALTER TABLE tasks ADD COLUMN own_gates INTEGER NOT NULL DEFAULT 0;
-- Since tasks have placed, only those of a terminal come without it, and their gates are the ones --gate gave them.
-- Those of before, or that were given a computer since, cannot be told from the rest.
UPDATE tasks SET own_gates = 1
	WHERE placed = 0 AND gates NOT IN ('', '[]', 'null') AND report_only = 0
	AND issue = '' AND proposal = '' AND schedule = '' AND guard = '' AND chat = ''
	AND created_at >= (SELECT applied_at FROM schema_migrations WHERE name = '0053-alter-tasks-placed');
