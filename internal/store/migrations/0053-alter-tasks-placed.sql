
ALTER TABLE tasks ADD COLUMN placed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN next_machine TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN moving INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN moved_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN ran_on TEXT NOT NULL DEFAULT '';
UPDATE tasks SET ran_on = CASE machine WHEN '' THEN 'server' ELSE machine END WHERE started_at != '';
UPDATE tasks SET placed = 1 WHERE machine != '';
ALTER TABLE devices ADD COLUMN asked_at TEXT NOT NULL DEFAULT '';
CREATE TABLE machine_places (
	name     TEXT PRIMARY KEY,
	repos    TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE task_leftovers (
	task    TEXT NOT NULL,
	machine TEXT NOT NULL,
	PRIMARY KEY (task, machine)
);