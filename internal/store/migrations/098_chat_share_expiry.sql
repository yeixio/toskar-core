-- When a shared chat's link stops by itself (#1824), in UTC; NULL is a link
-- that lasts until it's switched off.
ALTER TABLE chat_shares ADD COLUMN expires_at TEXT;
