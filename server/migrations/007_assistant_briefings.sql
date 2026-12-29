-- The original writable flag is strictly for recurring tasks. Never migrate it to other scopes.
ALTER TABLE assistant_grants ADD COLUMN writes TEXT NOT NULL DEFAULT '';
CREATE TABLE assistant_briefings(
 uid TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 rev INTEGER NOT NULL, settings TEXT NOT NULL);
-- Keep only fingerprints, partitioned by connection and query. No text, codes or tokens.
CREATE TABLE assistant_snapshots(
 id TEXT PRIMARY KEY, grant_id TEXT NOT NULL REFERENCES assistant_grants(id) ON DELETE CASCADE,
 filter TEXT NOT NULL, items TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE INDEX assistant_snapshot_filter ON assistant_snapshots(grant_id,filter,expires);
CREATE INDEX assistant_snapshot_expiry ON assistant_snapshots(expires);
