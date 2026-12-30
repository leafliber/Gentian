-- The application hashes existing identifiers in this same transaction
-- before advancing user_version, preserving unexpired confirmation links.
ALTER TABLE assistant_drafts RENAME COLUMN id TO token_hash;
DELETE FROM assistant_drafts WHERE expires<=unixepoch();
CREATE INDEX limits_expiry ON limits(expires);
