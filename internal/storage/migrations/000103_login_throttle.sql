-- Wrong passwords counted over all replicas of a server (#505). Written
-- only with --cluster; a single server counts in memory.
--
-- One row per user name (failures, locked_until_ms), one per address and
-- user name and one per address (recent_ms: when the latest failures were,
-- comma separated), and one per user name that signed in from an address.
-- id is an HMAC keyed by the replica secret, because people type passwords
-- into the name field. A row counts until expires_ms.
CREATE TABLE login_throttle (
    id              TEXT PRIMARY KEY,
    failures        BIGINT NOT NULL DEFAULT 0,
    locked_until_ms BIGINT NOT NULL DEFAULT 0,
    recent_ms       TEXT NOT NULL DEFAULT '',
    expires_ms      BIGINT NOT NULL
);
CREATE INDEX idx_login_throttle_expires ON login_throttle(expires_ms);
