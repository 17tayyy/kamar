-- The reviews of other people's pull requests: each time one was asked, by the task that runs it, the commit and the
-- base it is of, what its agent is given and what came of it. A task that is here does nothing else, and leaves the
-- tasks as it ends.
CREATE TABLE pull_reviews (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	repo     TEXT NOT NULL,
	number   INTEGER NOT NULL,
	sha      TEXT NOT NULL,
	base     TEXT NOT NULL,
	by_hand  INTEGER NOT NULL DEFAULT 0,
	task     TEXT NOT NULL,
	ask      TEXT NOT NULL,
	state    TEXT NOT NULL DEFAULT 'open',
	result   TEXT NOT NULL DEFAULT '',
	why      TEXT NOT NULL DEFAULT '',
	asked_at TEXT NOT NULL,
	ended_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX pull_reviews_of ON pull_reviews (repo, number, id);
CREATE INDEX pull_reviews_task ON pull_reviews (task);

-- Where the review of each pull request kamar reviews stands, as the watcher last saw it, and when the user last asked
-- for one by hand, until it starts.
CREATE TABLE pull_review_states (
	repo   TEXT NOT NULL,
	number INTEGER NOT NULL,
	sha    TEXT NOT NULL DEFAULT '',
	base   TEXT NOT NULL DEFAULT '',
	state  TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	why    TEXT NOT NULL DEFAULT '',
	until  TEXT NOT NULL DEFAULT '',
	asked  TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (repo, number)
);
