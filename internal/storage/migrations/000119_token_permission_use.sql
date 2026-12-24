-- When a personal access token last used each permission, and when it was
-- last refused for one it does not have (#626,
-- docs/design/access-policies.md). Milliseconds, 0 for never. That a
-- permission has no row says something only of the time since this migration.

CREATE TABLE token_permission_use (
    token_id   TEXT   NOT NULL REFERENCES auth_tokens(token_id) ON DELETE CASCADE,
    permission TEXT   NOT NULL,
    used_at    BIGINT NOT NULL DEFAULT 0,
    refused_at BIGINT NOT NULL DEFAULT 0,
    refused    BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (token_id, permission)
);
