-- Scans are replaced per source revision. A change to an announcement invalidates its evidence.
CREATE TABLE cycle_scans(
 doc TEXT PRIMARY KEY REFERENCES docs(id) ON DELETE CASCADE,
 hash TEXT NOT NULL, config INTEGER NOT NULL, checked INTEGER NOT NULL, retry INTEGER NOT NULL,
 method TEXT NOT NULL, rules TEXT NOT NULL);
CREATE TABLE task_progress(
 uid TEXT REFERENCES accounts(id) ON DELETE CASCADE, instance TEXT NOT NULL,
 done INTEGER NOT NULL, version INTEGER NOT NULL, updated INTEGER NOT NULL, ends INTEGER NOT NULL,
 PRIMARY KEY(uid,instance));
CREATE INDEX task_retention ON task_progress(ends);

-- Public clients use PKCE. No bearer tokens, refresh tokens or authorization codes are stored in plaintext.
CREATE TABLE assistant_clients(
 id TEXT PRIMARY KEY, name TEXT NOT NULL, redirects TEXT NOT NULL, method TEXT NOT NULL, secret TEXT NOT NULL, created INTEGER NOT NULL);
CREATE TABLE assistant_grants(
 id TEXT PRIMARY KEY, uid TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 client TEXT NOT NULL REFERENCES assistant_clients(id), audience TEXT NOT NULL, games TEXT NOT NULL,
 writable INTEGER NOT NULL, created INTEGER NOT NULL, expires INTEGER NOT NULL,
 accessed INTEGER NOT NULL DEFAULT 0, connected INTEGER NOT NULL DEFAULT 0, action TEXT NOT NULL DEFAULT '',
 access_hash TEXT UNIQUE, access_until INTEGER, refresh_hash TEXT UNIQUE);
CREATE INDEX assistant_owner ON assistant_grants(uid);
CREATE TABLE assistant_codes(
 hash TEXT PRIMARY KEY, grant_id TEXT NOT NULL REFERENCES assistant_grants(id) ON DELETE CASCADE,
 redirect TEXT NOT NULL, challenge TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE assistant_used(
 hash TEXT PRIMARY KEY, grant_id TEXT NOT NULL REFERENCES assistant_grants(id) ON DELETE CASCADE);
CREATE TABLE assistant_drafts(
 id TEXT PRIMARY KEY, grant_id TEXT NOT NULL REFERENCES assistant_grants(id) ON DELETE CASCADE,
 rev INTEGER NOT NULL, change TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE INDEX assistant_draft_expiry ON assistant_drafts(expires);
