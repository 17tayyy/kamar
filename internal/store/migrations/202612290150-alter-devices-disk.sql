-- The size of the disk of each computer and the room left on it, as JSON, as its kamar worker last said.
ALTER TABLE devices ADD COLUMN disk TEXT NOT NULL DEFAULT '';
