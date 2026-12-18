
ALTER TABLE tasks ADD COLUMN issue TEXT NOT NULL DEFAULT '';
CREATE INDEX tasks_issue ON tasks(issue) WHERE issue != '';