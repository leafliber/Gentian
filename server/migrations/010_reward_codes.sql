-- Keep broadcast schedules independent of low-frequency public code feeds.
INSERT INTO code_sources(game,enabled) VALUES ('planet',0),('roco',0),('ak',0),('endfield',0);
CREATE INDEX code_job_batch ON code_jobs(uid,channel,ready);
CREATE TABLE reward_feeds(
 game TEXT NOT NULL REFERENCES code_sources(game), feed TEXT NOT NULL,
 enabled INTEGER NOT NULL DEFAULT 1, checked INTEGER NOT NULL DEFAULT 0,
 success INTEGER NOT NULL DEFAULT 0, next INTEGER NOT NULL DEFAULT 0,
 failures INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(game,feed));
INSERT INTO reward_feeds(game,feed) VALUES
 ('ys','bwiki'),('sr','bwiki'),('zzz','bwiki'),('planet','bwiki'),('endfield','bwiki'),
 ('ys','miyoushe'),('sr','miyoushe'),('zzz','miyoushe'),('planet','miyoushe'),
 ('ww','kuro'),('ww','community'),
 ('roco','notices'),('ak','notices'),('endfield','notices'),
 ('roco','taptap'),('ak','taptap'),('endfield','taptap');
