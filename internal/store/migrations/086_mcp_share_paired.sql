-- A tool source an Admin shares with the paired computers: its tools can be
-- used from them, and run here (#1593).
ALTER TABLE mcp_servers ADD COLUMN share_paired INTEGER NOT NULL DEFAULT 0;
