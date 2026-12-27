-- Match the token digest lookup used by private calendar feeds.
CREATE INDEX calendar_digest ON accounts(substr(calendar,1,64)) WHERE calendar IS NOT NULL;
