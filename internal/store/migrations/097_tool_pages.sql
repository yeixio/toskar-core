-- Pages that show what a tool answered (#587, MCP Apps): which source's page
-- it is, and what the tool was asked and answered, for when the chat is
-- opened again. The page itself is read from the source each time.
CREATE TABLE tool_pages (
  id              TEXT PRIMARY KEY,
  conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  profile_id      TEXT NOT NULL,
  source_id       TEXT NOT NULL,
  source_name     TEXT NOT NULL,
  tool            TEXT NOT NULL,
  title           TEXT NOT NULL,
  uri             TEXT NOT NULL,
  args            TEXT NOT NULL,
  result          TEXT NOT NULL,
  created_at      TEXT NOT NULL
);
CREATE INDEX tool_pages_conversation ON tool_pages(conversation_id);
