-- Chats brought in from another assistant's export (#1359): chatgpt,
-- claude, or openwebui, so they're marked and can be removed in one step.
ALTER TABLE conversations ADD COLUMN imported_from TEXT NOT NULL DEFAULT '';
