-- Web API tools (#1139): a web API an Admin added, from an OpenAPI
-- description or as single requests, each operation a tool. The key is
-- kept in the secrets directory, never here.
CREATE TABLE IF NOT EXISTS web_apis (
    id TEXT PRIMARY KEY,
    def_json TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
