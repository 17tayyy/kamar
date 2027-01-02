-- When an issue of a proposal the user approved was last not created, for it to wait for them again, and when the last of
-- them was created or the user left it so. Those that already lacked one stay as they were.
ALTER TABLE proposals ADD COLUMN missed_at TEXT NOT NULL DEFAULT '';
ALTER TABLE proposals ADD COLUMN settled_at TEXT NOT NULL DEFAULT '';
CREATE INDEX proposals_missed ON proposals(missed_at) WHERE missed_at != '';
