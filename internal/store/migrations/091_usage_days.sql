-- Daily usage counts (#344): how much Toskar was used each day, with no
-- message, title, or search in them, so they outlive the run records they
-- are counted from. Days are this computer's.
CREATE TABLE usage_days (
  day        TEXT NOT NULL,
  -- source is chat, api, automation, or portal, as in runs.
  source     TEXT NOT NULL,
  client     TEXT NOT NULL,
  key_id     TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  requests   INTEGER NOT NULL DEFAULT 0,
  failed     INTEGER NOT NULL DEFAULT 0,
  -- online are those that sent something off the person's own computers.
  online     INTEGER NOT NULL DEFAULT 0,
  -- external are those a server outside Toskar answered, such as another
  -- company's AI.
  external   INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, source, client, key_id, profile_id)
);
CREATE TABLE usage_models (
  day               TEXT NOT NULL,
  model_id          TEXT NOT NULL,
  -- node is the computer that ran it, or '' for this one.
  node              TEXT NOT NULL,
  requests          INTEGER NOT NULL DEFAULT 0,
  prompt_tokens     INTEGER NOT NULL DEFAULT 0,
  completion_tokens INTEGER NOT NULL DEFAULT 0,
  -- The averages are these sums over how many reported one.
  speed_sum         REAL NOT NULL DEFAULT 0,
  speed_count       INTEGER NOT NULL DEFAULT 0,
  first_ms_sum      REAL NOT NULL DEFAULT 0,
  first_ms_count    INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, model_id, node)
);
