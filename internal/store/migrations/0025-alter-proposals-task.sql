
ALTER TABLE proposals ADD COLUMN task TEXT NOT NULL DEFAULT '';
ALTER TABLE proposals ADD COLUMN replaced_by TEXT NOT NULL DEFAULT '';
CREATE INDEX proposals_task ON proposals(task, state);