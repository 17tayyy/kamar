-- When a run that had joined an incident became the first of one of its own, for kamar to tell of it then.
ALTER TABLE guard_runs ADD COLUMN reopened_at TEXT NOT NULL DEFAULT '';
