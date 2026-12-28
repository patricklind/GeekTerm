-- What the synchronisation with other computers knows; see the package cloud.
-- value is what all agree on, seen what this computer had after the last time.
CREATE TABLE sync_records (
  key    TEXT PRIMARY KEY,
  at     INTEGER NOT NULL,
  device TEXT NOT NULL,
  gone   INTEGER NOT NULL,
  value  TEXT,
  seen   TEXT
);
