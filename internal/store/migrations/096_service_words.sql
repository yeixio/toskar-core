-- Which of their connected services a person uses for what (#192): words
-- from messages a service helped answer, never the messages. hits counts
-- the turns with the word that used the service, and misses those that
-- used no service though they could have.
CREATE TABLE service_words (
  person_id TEXT NOT NULL,
  service   TEXT NOT NULL,
  word      TEXT NOT NULL,
  hits      INTEGER NOT NULL DEFAULT 0,
  misses    INTEGER NOT NULL DEFAULT 0,
  used_at   TEXT NOT NULL,
  PRIMARY KEY (person_id, service, word)
);
