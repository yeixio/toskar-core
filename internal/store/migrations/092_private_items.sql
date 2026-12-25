-- Private items (#453): one person's notes and checklists, encrypted. Nothing
-- of an item is readable here but whose it is and when it changed.
CREATE TABLE private_keys (
  person_id  TEXT PRIMARY KEY REFERENCES people(id) ON DELETE CASCADE,
  -- The person's data key, sealed by this computer's key file; empty while
  -- a passphrase locks the items.
  by_computer   BLOB NOT NULL DEFAULT '',
  -- With a passphrase: the same key sealed by it, and by the recovery code.
  salt          BLOB NOT NULL DEFAULT '',
  by_passphrase BLOB NOT NULL DEFAULT '',
  by_recovery   BLOB NOT NULL DEFAULT ''
);
CREATE TABLE private_items (
  id         TEXT PRIMARY KEY,
  person_id  TEXT NOT NULL REFERENCES people(id) ON DELETE CASCADE,
  -- Its kind, title, text, entries, and pin, sealed by the person's key.
  sealed     BLOB NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX private_items_person ON private_items(person_id, updated_at);
