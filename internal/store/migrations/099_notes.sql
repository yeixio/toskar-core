-- Notes: what a person typed or recorded, and what a model on their own
-- computers made of it. Unlike private items these can be read by a model.
CREATE TABLE notes (
  id           TEXT PRIMARY KEY,
  person_id    TEXT NOT NULL,
  title        TEXT NOT NULL DEFAULT '',
  -- text is what the person typed.
  text         TEXT NOT NULL DEFAULT '',
  -- The recording is a file in artifacts, or '' when there's none.
  recording_id TEXT NOT NULL DEFAULT '',
  seconds      REAL NOT NULL DEFAULT 0,
  language     TEXT NOT NULL DEFAULT '',
  -- transcript is JSON, one entry a paragraph; heard_to is how far into
  -- the recording it goes, so an interrupted one is picked up there.
  transcript   TEXT NOT NULL DEFAULT '[]',
  heard_to     REAL NOT NULL DEFAULT 0,
  -- What the model wrote.
  summary      TEXT NOT NULL DEFAULT '',
  key_points   TEXT NOT NULL DEFAULT '[]',
  action_items TEXT NOT NULL DEFAULT '[]',
  -- status is '', waiting, transcribing, summarizing, or failed.
  status       TEXT NOT NULL DEFAULT '',
  -- error is why it failed, as a JSON error.
  error        TEXT NOT NULL DEFAULT '',
  queued_at    TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL,
  updated_at   TEXT NOT NULL
);
CREATE INDEX notes_person ON notes(person_id, updated_at);
CREATE INDEX notes_queue ON notes(status, queued_at);
