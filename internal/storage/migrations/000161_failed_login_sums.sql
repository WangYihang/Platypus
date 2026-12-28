-- Failed logins older than a month are summed, one row per hour, host, address
-- and user (docs/design/failed-login-sums.md).
--
-- sum_from_us: 0 for one event; else the row is a sum of times attempts, the
-- first at this time and the last at ts_us, in one hour.

ALTER TABLE host_auth_events ADD COLUMN sum_from_us BIGINT NOT NULL DEFAULT 0;

-- What is still to be summed. The condition is unsummedAuth in storage.
CREATE INDEX idx_host_auth_events_unsummed ON host_auth_events(host_id, ts_us)
 WHERE sum_from_us = 0 AND dup_of = ''
   AND (kind IN ('login_failed', 'invalid_user', 'login_denied', 'max_attempts', 'pam_auth_failed')
        OR kind = 'disconnect' AND details LIKE '%"reason"%');
