-- How long each step was at a task is kept in its measure too: the measures from before are made again as the database
-- opens, each from its report.
DELETE FROM task_measures;
