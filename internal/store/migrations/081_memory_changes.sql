-- Memory that learns (#1371): each change Toskar proposed on its own, kept
-- or rejected with a reason, so a kept one can be undone and the memory
-- taken back to an earlier day.
CREATE TABLE IF NOT EXISTS memory_changes (
    id TEXT PRIMARY KEY,
    person_id TEXT NOT NULL DEFAULT '',
    memory_id TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    before_content TEXT NOT NULL DEFAULT '',
    after_content TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT '',
    project_id TEXT NOT NULL DEFAULT '',
    conversation_id TEXT NOT NULL DEFAULT '',
    evidence TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS memory_changes_person ON memory_changes (person_id, created_at);
