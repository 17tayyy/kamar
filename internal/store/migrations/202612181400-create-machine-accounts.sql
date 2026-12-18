
CREATE TABLE machine_accounts (
	machine      TEXT PRIMARY KEY,
	tasks_named  INTEGER NOT NULL DEFAULT 0,
	tasks_folder TEXT NOT NULL DEFAULT '',
	accounts     TEXT NOT NULL DEFAULT '',
	accounts_at  TEXT NOT NULL DEFAULT ''
);

CREATE TABLE account_usage (
	account    TEXT PRIMARY KEY,
	usage      TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
