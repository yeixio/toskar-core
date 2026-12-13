-- Search chats by meaning (#1585): a vector of each message's meaning from
-- the installed embedding model, so History finds a chat by what it was
-- about, in any language, not only by its words. model_id tells when a
-- vector is from another model.
CREATE TABLE IF NOT EXISTS message_vectors (
    message_id TEXT PRIMARY KEY,
    model_id TEXT NOT NULL,
    vector BLOB NOT NULL
);
