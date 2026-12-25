-- What the bot of the whole server (--feishu-webhook) told last of a host, so
-- that a restart repeats nothing and forgets nothing.
--
-- host_presence is for the channels of projects. It is updated without regard
-- to mutes, so the bot cannot compare with it.

CREATE TABLE bot_presence (
    host_id TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    online  BIGINT NOT NULL
);
