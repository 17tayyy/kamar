-- What the reviewer of a task's change left to do once it is deployed, as nothing before could show it. It is apart from
-- release_checks: a new release takes none of it away, and each is there until someone marks it as done, at done_at. Its
-- pull request is the task's, and repo and number say it once the task is deleted.
CREATE TABLE after_deploy (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	task    TEXT NOT NULL,
	what    TEXT NOT NULL,
	why     TEXT NOT NULL DEFAULT '',
	session TEXT NOT NULL DEFAULT '',
	machine TEXT NOT NULL DEFAULT '',
	user    INTEGER NOT NULL DEFAULT 0,
	done_at TEXT NOT NULL DEFAULT '',
	repo    TEXT NOT NULL DEFAULT '',
	number  INTEGER NOT NULL DEFAULT 0,
	UNIQUE (task, what)
);
