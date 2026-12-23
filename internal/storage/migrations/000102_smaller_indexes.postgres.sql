-- PostgreSQL body of 000102_smaller_indexes.sql.
--
-- The new indexes come first: while they are built, other servers still read
-- login events. DROP INDEX stops that until the end of the transaction.

CREATE INDEX idx_host_auth_events_host_ts ON host_auth_events(host_id, ts_us);
CREATE INDEX idx_host_auth_events_host_kind_ts ON host_auth_events(host_id, kind, ts_us);
CREATE INDEX idx_host_auth_events_project_ts ON host_auth_events(project_id, ts_us);
CREATE INDEX idx_host_auth_events_ip_ts ON host_auth_events(project_id, remote_ip, ts_us) WHERE remote_ip <> '';
CREATE INDEX idx_host_auth_events_user_ts ON host_auth_events(project_id, username, ts_us) WHERE username <> '';

DROP INDEX idx_host_auth_events_host;
DROP INDEX idx_host_auth_events_host_kind;
DROP INDEX idx_host_auth_events_project;
DROP INDEX idx_host_auth_events_ip;
DROP INDEX idx_host_auth_events_user;
DROP INDEX idx_host_auth_events_collected;
DROP INDEX idx_host_command_history_host_time;
DROP INDEX idx_host_command_history_project_time;
