-- Only official public programme data. No game accounts or redemption tokens.
CREATE TABLE code_sources(
 game TEXT PRIMARY KEY, enabled INTEGER NOT NULL DEFAULT 1,
 checked INTEGER NOT NULL DEFAULT 0, success INTEGER NOT NULL DEFAULT 0,
 next INTEGER NOT NULL DEFAULT 0, failures INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '');
INSERT INTO code_sources(game) VALUES('ys'),('sr'),('zzz'),('ww');
CREATE TABLE code_drops(
 id TEXT PRIMARY KEY, game TEXT NOT NULL REFERENCES code_sources(game),
 anchor INTEGER NOT NULL, body TEXT NOT NULL);
CREATE INDEX code_game ON code_drops(game,anchor DESC);
CREATE TABLE code_history(
 id INTEGER PRIMARY KEY, campaign TEXT NOT NULL REFERENCES code_drops(id),
 at INTEGER NOT NULL, revision INTEGER NOT NULL, note TEXT NOT NULL, body TEXT NOT NULL);
CREATE INDEX code_revision ON code_history(campaign,id DESC);
CREATE TABLE code_marks(
 uid TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 code TEXT NOT NULL, PRIMARY KEY(uid,code));
CREATE TABLE code_jobs(
 id TEXT PRIMARY KEY, uid TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 channel TEXT NOT NULL, campaign TEXT NOT NULL REFERENCES code_drops(id),
 ready INTEGER NOT NULL, first INTEGER NOT NULL, codes TEXT NOT NULL);
CREATE INDEX code_ready ON code_jobs(ready);
CREATE TABLE code_reads(
 id TEXT PRIMARY KEY, at INTEGER NOT NULL, result TEXT NOT NULL);
