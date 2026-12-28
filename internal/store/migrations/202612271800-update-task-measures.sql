-- What each agent did in a task is kept in its measure too: the measures from before are made again as the database opens,
-- each from its report, as those of the tasks that ended before there were any.
DELETE FROM task_measures;
