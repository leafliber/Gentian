-- Start the observation window at rollout, even for long-standing accounts.
-- No historical activity is inferred from registration or notification delivery.
CREATE TABLE account_activity(
 uid TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 observed_since INTEGER NOT NULL DEFAULT (unixepoch()),
 last_login INTEGER NOT NULL DEFAULT 0,
 last_active INTEGER NOT NULL DEFAULT 0,
 last_calendar INTEGER NOT NULL DEFAULT 0,
 last_assistant INTEGER NOT NULL DEFAULT 0,
 -- A future policy can scan this index with its own cutoff and recheck it
 -- before taking action. The observation start is never reported as a visit.
 idle_since INTEGER GENERATED ALWAYS AS
   (max(observed_since,last_active,last_calendar,last_assistant)) VIRTUAL);
INSERT INTO account_activity(uid) SELECT id FROM accounts;
CREATE INDEX account_idle ON account_activity(idle_since,uid);
CREATE TRIGGER observe_account AFTER INSERT ON accounts
 BEGIN
 INSERT INTO account_activity(uid) VALUES(NEW.id);
 END;

-- Persist successful logins and tool calls in the originating transaction.
-- Expiring a session or revoking a grant must not erase the last use.
CREATE TRIGGER observe_login AFTER INSERT ON sessions
 WHEN NEW.created>0 AND NEW.expires>unixepoch()
 BEGIN
 UPDATE account_activity SET last_login=max(last_login,NEW.created),
  last_active=max(last_active,NEW.created) WHERE uid=NEW.uid;
 END;
CREATE TRIGGER observe_assistant AFTER UPDATE OF accessed ON assistant_grants
 BEGIN
 UPDATE account_activity SET last_assistant=NEW.accessed
  WHERE uid=NEW.uid AND last_assistant<NEW.accessed;
 END;
