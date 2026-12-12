-- What words mean in a data source, learned when someone answered a
-- clarifying question (#1372): "active customer" is ordered in 90 days.
CREATE TABLE IF NOT EXISTS data_meanings (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL,
    term TEXT NOT NULL,
    meaning TEXT NOT NULL,
    person_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (source_id, term)
);
