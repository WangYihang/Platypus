-- Sign in with a passkey (#699, docs/design/passkeys.md).
--
-- user_passkeys: id is the SHA-256 of the credential ID, rp_id the host name
-- that the passkey belongs to, credential its public key, flags and counter as
-- JSON. It has no secret.
--
-- passkey_sessions: the sessions that were signed in with a passkey. One that
-- was removed may still be here, for the session that removed it.
--
-- used_challenges: SHA-256 of each challenge that was answered, until it is too
-- old to be answered again.

CREATE TABLE user_passkeys (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rp_id           TEXT NOT NULL,
    name            TEXT NOT NULL,
    credential      TEXT NOT NULL,
    created_at_ms   BIGINT NOT NULL,
    last_used_at_ms BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_user_passkeys_user ON user_passkeys(user_id);

CREATE TABLE passkey_sessions (
    token_id   TEXT PRIMARY KEY REFERENCES auth_tokens(token_id) ON DELETE CASCADE,
    passkey_id TEXT NOT NULL
);

CREATE INDEX idx_passkey_sessions_passkey ON passkey_sessions(passkey_id);

CREATE TABLE used_challenges (
    hash          TEXT PRIMARY KEY,
    expires_at_ms BIGINT NOT NULL
);
