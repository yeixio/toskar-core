-- What a benchmark measured that was shared with the community (#964), so it
-- can be seen and taken back after the benchmark itself is gone.
CREATE TABLE shared_benchmarks (
  remote_key TEXT PRIMARY KEY,
  model_id   TEXT NOT NULL,
  model_name TEXT NOT NULL,
  sent       TEXT NOT NULL,
  shared_at  TEXT NOT NULL
);
CREATE INDEX shared_benchmarks_model ON shared_benchmarks(model_id);
