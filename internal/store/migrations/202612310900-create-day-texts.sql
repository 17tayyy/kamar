-- What an agent wrote of each day of the history: its summary, what its works are about and each of them in a sentence.
CREATE TABLE day_texts (
	day  TEXT PRIMARY KEY,
	text TEXT NOT NULL,
	at   TEXT NOT NULL
);
CREATE INDEX pull_reviews_ended ON pull_reviews (ended_at);
