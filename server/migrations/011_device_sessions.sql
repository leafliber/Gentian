-- Preserve only the most recent subscription of each live, matching session.
-- The existing devices table has no incoming foreign keys.
ALTER TABLE devices RENAME TO old_devices;
CREATE TABLE devices(
 id TEXT PRIMARY KEY, uid TEXT NOT NULL REFERENCES accounts(id), body TEXT,
 session TEXT NOT NULL UNIQUE REFERENCES sessions(id) ON DELETE CASCADE,
 created INTEGER, failures INTEGER NOT NULL DEFAULT 0, retry INTEGER NOT NULL DEFAULT 0);
INSERT OR REPLACE INTO devices(id,uid,body,session,created)
 SELECT d.id,d.uid,d.body,d.session,d.created FROM old_devices d
 JOIN sessions s ON s.id=d.session AND s.uid=d.uid
 WHERE s.expires>unixepoch() ORDER BY d.created,d.rowid;
DROP TABLE old_devices;
CREATE INDEX devices_uid ON devices(uid);

-- Expiration takes effect even between sweeps and for pending deliveries.
CREATE VIEW active_devices AS
 SELECT d.* FROM devices d JOIN sessions s ON s.id=d.session AND s.uid=d.uid
 WHERE s.expires>unixepoch();
