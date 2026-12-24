-- A second factor at sign-in (#610, docs/design/second-factor.md).
--
-- user_totp: the authenticator app of a user. secret is sealed with the
-- key-encryption key. last_step is the last 30 seconds whose code was used, so
-- that a code works once. failures counts the wrong codes in a row.
--
-- user_recovery_codes: SHA-256 of each code that is left.

CREATE TABLE user_totp (
    user_id         TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    secret          TEXT NOT NULL,
    last_step       BIGINT NOT NULL,
    failures        BIGINT NOT NULL DEFAULT 0,
    locked_until_ms BIGINT NOT NULL DEFAULT 0,
    created_at_ms   BIGINT NOT NULL
);

CREATE TABLE user_recovery_codes (
    code_hash TEXT PRIMARY KEY,
    user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX idx_user_recovery_codes_user ON user_recovery_codes(user_id);
