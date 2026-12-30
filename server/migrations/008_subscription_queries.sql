-- Keep the 30-second sweep proportional to pending work and expired rows.
CREATE INDEX deliveries_expiry ON deliveries(ts);
CREATE INDEX sessions_expiry ON sessions(expires);
CREATE INDEX device_session ON devices(session);
CREATE INDEX change_by_event ON subscription_changes(event);
CREATE INDEX recent_change_time ON recent_changes(at);
CREATE INDEX code_read_expiry ON code_reads(at);

-- Only index opted-in accounts. Malformed legacy preferences must not
-- abort migration or prevent delivery to other accounts.
CREATE INDEX email_subscribers ON accounts(id)
 WHERE CASE WHEN email IS NOT NULL AND json_valid(prefs) THEN json_extract(prefs,'$.email') END=1;

-- Most documents have no recurrence rules. Older scans encoded an empty
-- result as either [] or null. Keep both out of the active catalogue.
CREATE INDEX cycle_rules_present ON cycle_scans(doc) WHERE rules NOT IN ('[]','null');

-- Revocation and cleanup cascade from client to grant to dependent records.
CREATE INDEX client_created ON assistant_clients(created);
CREATE INDEX grants_by_client ON assistant_grants(client);
CREATE INDEX grant_expiry ON assistant_grants(expires);
CREATE INDEX grant_pending ON assistant_grants(created) WHERE access_hash IS NULL;
CREATE INDEX codes_by_grant ON assistant_codes(grant_id);
CREATE INDEX drafts_by_grant ON assistant_drafts(grant_id);
CREATE INDEX used_by_grant ON assistant_used(grant_id);
