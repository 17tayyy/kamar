
ALTER TABLE guard_runs ADD COLUMN incident TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN cause TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN issue TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN seen TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN data TEXT NOT NULL DEFAULT '';
ALTER TABLE guard_runs ADD COLUMN tasked_at TEXT NOT NULL DEFAULT '';
CREATE INDEX guard_runs_incident ON guard_runs(guard, incident);
CREATE INDEX guard_runs_issue ON guard_runs(guard, issue);
CREATE TABLE guard_counts (
	guard TEXT NOT NULL,
	issue TEXT NOT NULL,
	at    TEXT NOT NULL,
	count INTEGER NOT NULL
);
CREATE INDEX guard_counts_issue ON guard_counts(guard, issue, at);
ALTER TABLE task_messages ADD COLUMN sender TEXT NOT NULL DEFAULT '';
UPDATE guard_runs SET issue = substr(key, 7), cause = 'new'
	WHERE key LIKE 'error:%' AND issue = '' AND guard IN (SELECT id FROM guards WHERE kind = 'errors');
INSERT OR IGNORE INTO flags (name, value, updated_at)
	SELECT 'guard-watching:' || id, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM guards WHERE kind = 'errors';