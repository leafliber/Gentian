-- One receipt per affected account and event, independent from email/push delivery.
CREATE TABLE subscription_changes(
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 uid TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 event TEXT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
 at INTEGER NOT NULL, seen INTEGER NOT NULL DEFAULT 0,
 previous TEXT NOT NULL, current TEXT NOT NULL,
 UNIQUE(uid,event));
CREATE INDEX recent_subscription_changes ON subscription_changes(uid,seen,id DESC);
CREATE INDEX expire_subscription_changes ON subscription_changes(at);

-- The public feed contains schedule facts only, even if there are no subscribers.
CREATE TABLE recent_changes(
 id INTEGER PRIMARY KEY,
 event TEXT NOT NULL UNIQUE REFERENCES events(id) ON DELETE CASCADE,
 at INTEGER NOT NULL,
 previous TEXT NOT NULL, current TEXT NOT NULL);
