-- A chat shared as a read-only page on the home network (#1585). The token
-- is the page's address; removing the row switches the link off.
CREATE TABLE IF NOT EXISTS chat_shares (
    token TEXT PRIMARY KEY,
    conversation_id TEXT NOT NULL UNIQUE,
    person_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
