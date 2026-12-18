
CREATE TABLE subscriptions (
	endpoint   TEXT PRIMARY KEY,
	device     TEXT NOT NULL,
	p256dh     TEXT NOT NULL,
	auth       TEXT NOT NULL,
	lang       TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	sent_at    TEXT NOT NULL DEFAULT '',
	error      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX subscriptions_device ON subscriptions(device);