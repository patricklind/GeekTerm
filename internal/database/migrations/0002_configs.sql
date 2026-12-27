-- Saved configurations of equipment. They hold secrets, so data is encrypted;
-- the key is in the keychain of the operating system. device is a session's id,
-- or an address, and is no foreign key: what is saved outlives its session.
CREATE TABLE configs (
  id     TEXT PRIMARY KEY,
  device TEXT NOT NULL,
  name   TEXT NOT NULL,
  host   TEXT NOT NULL,
  kind   TEXT NOT NULL,
  at     INTEGER NOT NULL,
  seen   INTEGER NOT NULL,
  lines  INTEGER NOT NULL,
  data   BLOB NOT NULL
);
CREATE INDEX configs_device ON configs(device, at);
