-- v2: share links.
CREATE TABLE IF NOT EXISTS shares (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  token          TEXT    NOT NULL,
  source_id      TEXT    NOT NULL,
  path           TEXT    NOT NULL,
  is_dir         INTEGER NOT NULL,
  password_hash  TEXT,
  expires_at     TEXT,
  max_downloads  INTEGER,
  downloads      INTEGER NOT NULL DEFAULT 0,
  created_by     INTEGER NOT NULL,
  created_at     TEXT    NOT NULL,
  last_access_at TEXT,
  disabled       INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS shares_token ON shares(token);
CREATE INDEX IF NOT EXISTS shares_created_by ON shares(created_by);
