-- Waking a paired computer that sleeps (#1362): whether to, and what it said
-- while it was awake, as JSON: its network cards and its installed models.
ALTER TABLE nodes ADD COLUMN wake_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN wake_json TEXT;
