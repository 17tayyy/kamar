-- What the runs of each task that ended cost, for a list to say it without reading its report: usd is NULL when no run
-- of the task said what it cost.
CREATE TABLE task_costs (
	task TEXT PRIMARY KEY,
	usd  REAL
);
-- A pull request by when it merged or closed, and by its task, for the history to read a few days of thousands of them.
CREATE INDEX pulls_ended ON pulls (julianday(COALESCE(json_extract(pull, '$.merged'), json_extract(pull, '$.closed'), updated_at)));
CREATE INDEX pulls_task ON pulls (task_id);
