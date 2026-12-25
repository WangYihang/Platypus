-- Hosts that join by themselves with a key (#680, docs/design/join-key.md).
--
-- projects.join_enabled: the project's switch, off by default.
--
-- join_keys: what an enrollment token has more if it is a join key. door
-- follows from the secret and is what the hosts of the project know of it.
-- server_endpoint is told to who enrolls; in_key, that the key has it too. addrs and networks are JSON arrays
-- of texts, tags of [key, value]. writes_tags: who made the key could write
-- every tag, also those that decide what a member sees.
--
-- join_uses: which key pair used it, so that a request that is sent again
-- takes no second use.

ALTER TABLE projects ADD COLUMN join_enabled BIGINT NOT NULL DEFAULT 0;

CREATE TABLE join_keys (
    token_id        TEXT PRIMARY KEY REFERENCES enrollment_tokens(token_id) ON DELETE CASCADE,
    door            TEXT NOT NULL,
    server_endpoint TEXT NOT NULL,
    in_key          BIGINT NOT NULL DEFAULT 0,
    addrs           TEXT NOT NULL DEFAULT '[]',
    networks        TEXT NOT NULL DEFAULT '[]',
    tags            TEXT NOT NULL DEFAULT '[]',
    writes_tags     BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE join_uses (
    token_id  TEXT NOT NULL REFERENCES join_keys(token_id) ON DELETE CASCADE,
    key_hash  TEXT NOT NULL,
    agent_id  TEXT NOT NULL,
    used_unix BIGINT NOT NULL,
    PRIMARY KEY (token_id, key_hash)
);
