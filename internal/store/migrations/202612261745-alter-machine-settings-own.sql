-- Which of the two Settings say nothing of, so that the computer goes by its own file there.
ALTER TABLE machine_settings ADD COLUMN own_slots INTEGER NOT NULL DEFAULT 0;
ALTER TABLE machine_settings ADD COLUMN own_memory INTEGER NOT NULL DEFAULT 0;
