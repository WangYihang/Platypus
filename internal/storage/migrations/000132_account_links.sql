-- Links that invite somebody or let them set a new password (#657,
-- docs/design/invite-and-end.md). secret_hash is the SHA-256 in hex; the secret
-- is stored nowhere. user_id is whose password the link sets, NULL for an
-- invitation, which gives role and projects (JSON). made_by and token_id are
-- checked again when it is used. confirmed: the maker gave password and code
-- for the link of an administrator. Times are Unix milliseconds.
CREATE TABLE account_links (
    id          TEXT PRIMARY KEY,
    secret_hash TEXT NOT NULL,
    user_id     TEXT REFERENCES users(id) ON DELETE CASCADE,
    recipient   TEXT NOT NULL DEFAULT '',
    role        TEXT NOT NULL DEFAULT '',
    projects    TEXT NOT NULL DEFAULT '[]',
    made_by     TEXT NOT NULL,
    token_id    TEXT NOT NULL DEFAULT '',
    confirmed   BIGINT NOT NULL DEFAULT 0,
    created_at  BIGINT NOT NULL,
    expires_at  BIGINT NOT NULL
);

CREATE UNIQUE INDEX idx_account_links_user ON account_links(user_id) WHERE user_id IS NOT NULL;
