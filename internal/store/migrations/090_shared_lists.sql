-- Shared lists (#1364): lists every Member can read and change, such as the
-- shopping list. The shopping list is made the first time it's needed.
CREATE TABLE shared_lists (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  -- name_key is the name as chat matches it: lowercase, without "list".
  name_key   TEXT NOT NULL UNIQUE,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE TABLE shared_list_items (
  id         TEXT PRIMARY KEY,
  list_id    TEXT NOT NULL REFERENCES shared_lists(id) ON DELETE CASCADE,
  text       TEXT NOT NULL,
  done       INTEGER NOT NULL DEFAULT 0,
  added_by   TEXT NOT NULL DEFAULT '',
  done_by    TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX shared_list_items_list ON shared_list_items(list_id, created_at);
