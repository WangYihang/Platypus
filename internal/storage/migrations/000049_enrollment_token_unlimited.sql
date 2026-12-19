-- platypus:contract enrollment_tokens accepts NULL expires_at/max_uses; older servers cannot scan unlimited tokens
--
-- Enrollment tokens can now represent "never expires" (expires_at
-- IS NULL) and "unlimited uses" (max_uses IS NULL) directly instead of
-- far-future timestamps or max-int ceilings.
--
-- SQLite cannot drop NOT NULL or CHECK constraints in place, so the
-- table is rebuilt. The migration runner disables foreign_keys on the
-- migration connection and runs PRAGMA foreign_key_check after commit
-- because install_download_tokens.consumed_pat_id and
-- install_download_pats.pat_token_id reference enrollment_tokens.

CREATE TABLE enrollment_tokens_new (
    token_id           TEXT PRIMARY KEY,
    secret_hash        BLOB NOT NULL,
    project_id         TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    issued_by_user     TEXT NOT NULL REFERENCES users(id),
    issued_at          DATETIME NOT NULL,
    expires_at         DATETIME,
    max_uses           INTEGER,
    uses               INTEGER NOT NULL DEFAULT 0,
    binding_machine_id TEXT,
    binding_host_alias TEXT,
    description        TEXT,
    revoked            INTEGER NOT NULL DEFAULT 0 CHECK (revoked IN (0, 1)),
    revoked_at         DATETIME,
    revoked_by_user    TEXT REFERENCES users(id),
    revoked_reason     TEXT,
    auto_approve       INTEGER NOT NULL DEFAULT 0 CHECK (auto_approve IN (0, 1)),
    CHECK (max_uses IS NULL OR max_uses >= 1),
    CHECK (uses >= 0 AND (max_uses IS NULL OR uses <= max_uses)),
    CHECK (revoked = 0 OR revoked_at IS NOT NULL)
);

INSERT INTO enrollment_tokens_new (
    token_id, secret_hash, project_id, issued_by_user, issued_at,
    expires_at, max_uses, uses, binding_machine_id, binding_host_alias,
    description, revoked, revoked_at, revoked_by_user, revoked_reason,
    auto_approve
)
SELECT token_id, secret_hash, project_id, issued_by_user, issued_at,
       expires_at, max_uses, uses, binding_machine_id, binding_host_alias,
       description, revoked, revoked_at, revoked_by_user, revoked_reason,
       auto_approve
  FROM enrollment_tokens;

DROP TABLE enrollment_tokens;
ALTER TABLE enrollment_tokens_new RENAME TO enrollment_tokens;

CREATE INDEX idx_enrollment_unrevoked
    ON enrollment_tokens(project_id, expires_at) WHERE revoked = 0;
