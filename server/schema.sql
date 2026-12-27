-- AI settings and encrypted credentials. Artwork files are outside SQLite.
CREATE TABLE config(id INTEGER PRIMARY KEY,body TEXT NOT NULL,secret TEXT NOT NULL,rev INTEGER NOT NULL);
CREATE TABLE art_sync(
 game TEXT PRIMARY KEY, checked INTEGER NOT NULL, success INTEGER NOT NULL,
 signal TEXT NOT NULL, release TEXT NOT NULL, retry INTEGER NOT NULL, failures INTEGER NOT NULL, err TEXT NOT NULL);

-- Ingestion, revisions, processing queue and history.
CREATE TABLE sources(game TEXT PRIMARY KEY,checked INTEGER,success INTEGER,total INTEGER,err TEXT);
CREATE TABLE docs(id TEXT PRIMARY KEY, game TEXT NOT NULL, hash TEXT NOT NULL, body TEXT NOT NULL,
 priority INTEGER, state TEXT, attempts INTEGER DEFAULT 0, retry INTEGER, updated INTEGER, note TEXT DEFAULT '', seen INTEGER);
CREATE INDEX queue ON docs(state,retry,priority);
CREATE INDEX docs_updated ON docs(updated DESC,id);
CREATE TABLE poster_checks(
 url TEXT PRIMARY KEY, checked INTEGER NOT NULL, stamp TEXT NOT NULL DEFAULT '',
 candidate TEXT NOT NULL DEFAULT '', changes INTEGER NOT NULL DEFAULT 0);
CREATE TABLE poster_pages(
 doc TEXT NOT NULL REFERENCES docs(id) ON DELETE CASCADE, page INTEGER NOT NULL,
 cache_key TEXT NOT NULL, events TEXT NOT NULL, PRIMARY KEY(doc,page));
CREATE TABLE doc_revisions(
 doc TEXT NOT NULL REFERENCES docs(id), rev INTEGER NOT NULL, at INTEGER NOT NULL,
 body TEXT NOT NULL, original_title TEXT NOT NULL, original_content TEXT NOT NULL,
 settled INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(doc,rev));
CREATE TABLE paused_games(game TEXT PRIMARY KEY);
CREATE TABLE manual_jobs(doc TEXT PRIMARY KEY REFERENCES docs(id),requested INTEGER NOT NULL);
CREATE TABLE doc_history(id INTEGER PRIMARY KEY,doc TEXT NOT NULL REFERENCES docs(id),at INTEGER NOT NULL,
 state TEXT NOT NULL,note TEXT NOT NULL,retry INTEGER DEFAULT 0,trace TEXT);
CREATE INDEX doc_history_idx ON doc_history(doc,id DESC);
CREATE TRIGGER log_initial_queue AFTER INSERT ON docs WHEN NEW.state='queued'
 BEGIN
 INSERT INTO doc_history(doc,at,state,note) VALUES(NEW.id,NEW.updated,NEW.state,NEW.note);
 END;
CREATE TRIGGER log_requeue AFTER UPDATE OF state ON docs WHEN NEW.state='queued'
 BEGIN
 INSERT INTO doc_history(doc,at,state,note) VALUES(NEW.id,NEW.updated,NEW.state,NEW.note);
 END;

-- Calendar, cross-check results and usage.
CREATE TABLE events(id TEXT PRIMARY KEY,doc TEXT NOT NULL REFERENCES docs(id), body TEXT NOT NULL,sequence INTEGER,updated INTEGER);
CREATE INDEX sourceevents ON events(doc);
CREATE TABLE schedule_reviews(
 event TEXT PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE, sequence INTEGER NOT NULL,
 source_hash TEXT NOT NULL, reference TEXT NOT NULL REFERENCES docs(id), reference_hash TEXT NOT NULL,
 cache_key TEXT NOT NULL, checked INTEGER NOT NULL, result TEXT NOT NULL);
CREATE TABLE usage(day TEXT PRIMARY KEY, calls INTEGER,inputs INTEGER,outputs INTEGER);

-- Subscription identities and temporary authentication state.
CREATE TABLE accounts(id TEXT PRIMARY KEY,email TEXT UNIQUE,created INTEGER,prefs TEXT NOT NULL DEFAULT '{}',rev INTEGER DEFAULT 0,calendar TEXT UNIQUE);
CREATE TABLE passkeys(id TEXT PRIMARY KEY,uid TEXT REFERENCES accounts(id),body TEXT,created INTEGER);
CREATE TABLE sessions(id TEXT PRIMARY KEY,uid TEXT REFERENCES accounts(id),expires INTEGER,created INTEGER);
CREATE TABLE challenges(id TEXT PRIMARY KEY,kind TEXT,uid TEXT,address TEXT,body TEXT,expires INTEGER,attempts INTEGER DEFAULT 0);
CREATE TABLE limits(id TEXT PRIMARY KEY,count INTEGER,expires INTEGER);

-- Notification channels, delivery tracking and pending changes.
CREATE TABLE devices(id TEXT PRIMARY KEY,uid TEXT REFERENCES accounts(id),body TEXT,session TEXT,created INTEGER);
CREATE TABLE deliveries(id TEXT PRIMARY KEY,uid TEXT,channel TEXT,ts INTEGER,attempts INTEGER,retry INTEGER,done INTEGER);
CREATE TABLE paused_notifications(uid TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE);
CREATE TABLE change_outbox(
 event TEXT NOT NULL REFERENCES events(id),uid TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 channel TEXT NOT NULL, destination TEXT NOT NULL, created INTEGER NOT NULL,
 previous TEXT NOT NULL, current TEXT NOT NULL, delivery TEXT NOT NULL UNIQUE,
 PRIMARY KEY(event,uid,channel));
CREATE INDEX change_pending ON change_outbox(created);
CREATE INDEX keys_uid ON passkeys(uid);
CREATE INDEX devices_uid ON devices(uid);
CREATE INDEX sessions_uid ON sessions(uid);
