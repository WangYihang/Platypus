-- Shared failed-login throttle for multi-replica deployments (#505).
--
-- login_throttle_failures: one row per failed password attempt still
-- inside the rolling window. ip and username are the values
-- /api/v1/auth/login was called with; there is no foreign key to users
-- because an attempt may name an account that does not exist.
-- failed_at_ms is Unix milliseconds.
--
-- login_throttle_users: one row per username's failed-login streak and
-- backoff lock. The row outlives the per-address window so rotating
-- addresses does not escape the username lock. last_failure_ms and
-- locked_until_ms are Unix milliseconds.
--
-- New tables only: an older server sharing the database ignores them.

CREATE TABLE login_throttle_failures (
    ip           TEXT NOT NULL,
    username     TEXT NOT NULL,
    failed_at_ms BIGINT NOT NULL
);

CREATE INDEX idx_login_throttle_failures_key
    ON login_throttle_failures(ip, username, failed_at_ms);
CREATE INDEX idx_login_throttle_failures_time
    ON login_throttle_failures(failed_at_ms);

CREATE TABLE login_throttle_users (
    username        TEXT PRIMARY KEY,
    failures        BIGINT NOT NULL,
    last_failure_ms BIGINT NOT NULL,
    locked_until_ms BIGINT NOT NULL
);

CREATE INDEX idx_login_throttle_users_last_failure
    ON login_throttle_users(last_failure_ms);
