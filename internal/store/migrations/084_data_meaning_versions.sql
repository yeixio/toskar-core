-- What a word in a data source meant before it was changed or forgotten
-- (#1587), so an earlier meaning can be read and brought back.
CREATE TABLE IF NOT EXISTS data_meaning_versions (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL,
    term TEXT NOT NULL,
    meaning TEXT NOT NULL,
    person_id TEXT NOT NULL DEFAULT '',
    forgotten INTEGER NOT NULL DEFAULT 0,
    changed_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS data_meaning_versions_term ON data_meaning_versions (source_id, term, changed_at);
