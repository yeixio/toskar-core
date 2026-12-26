-- The access record (#232): who signed in, opened, changed, or deleted what.
-- Rows are only added, and go only when they're older than the record is kept.
CREATE TABLE access_record (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  at        TEXT NOT NULL,
  person_id TEXT NOT NULL,
  person    TEXT NOT NULL,
  via       TEXT NOT NULL,
  address   TEXT NOT NULL,
  action    TEXT NOT NULL,
  target    TEXT NOT NULL
);
CREATE INDEX access_record_at ON access_record(at);
CREATE TRIGGER access_record_kept BEFORE UPDATE ON access_record
BEGIN SELECT RAISE(ABORT, 'the access record is never changed'); END;
