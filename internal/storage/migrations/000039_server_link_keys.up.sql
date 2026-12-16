-- 000039_server_link_keys.up.sql — the server's Noise static keys (#426).
--
-- Agents authenticate the server by a Noise static key pinned at
-- install, not by its TLS certificate, so the link works through any
-- TLS-terminating proxy. The private half is AES-GCM-sealed under the
-- KEK, like project CA keys.
--
-- state:
--   primary  — the key new install commands carry and agents are told
--              to dial with. Exactly one.
--   accepted — a former primary still answered during a rotation so
--              agents that have not reconnected yet keep working.
--   retired  — no longer answered; kept for the audit trail.
CREATE TABLE server_link_keys (
    key_id        TEXT PRIMARY KEY,      -- hex of SHA-256(public_key)[:8]
    public_key    BLOB NOT NULL,         -- X25519, 32 bytes
    privkey_nonce BLOB NOT NULL,
    privkey_ct    BLOB NOT NULL,
    state         TEXT NOT NULL CHECK (state IN ('primary', 'accepted', 'retired')),
    created_at    DATETIME NOT NULL,
    retired_at    DATETIME
);

CREATE UNIQUE INDEX idx_server_link_keys_one_primary
    ON server_link_keys(state) WHERE state = 'primary';
