-- v3: resumable uploads.
CREATE TABLE IF NOT EXISTS uploads (
  id         TEXT    PRIMARY KEY,
  user_id    INTEGER NOT NULL,
  source_id  TEXT    NOT NULL,
  path       TEXT    NOT NULL,
  size       INTEGER NOT NULL,
  offset     INTEGER NOT NULL DEFAULT 0,
  overwrite  INTEGER NOT NULL DEFAULT 0,
  modified   TEXT,
  created_at TEXT    NOT NULL,
  expires_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS uploads_user ON uploads(user_id);
CREATE INDEX IF NOT EXISTS uploads_source ON uploads(source_id);
