-- Smaller indexes (#560): 2 of 12.7 GB with 1,000 hosts and a year of data.
--
-- The indexes of login events by host, kind, project, address and user ended
-- with the id of the event, 36 characters, to order events of the same time.
-- The database sorts those few itself now.
--
-- Not needed any more: two indexes that are the beginning of the _order
-- ones of 000065, and the one by time of collection. The login alerts ask by
-- that time, but always with a limit on the time of the event too.
--
-- One index goes before the next is built, so that it fills the free space.

DROP INDEX idx_host_command_history_host_time;
DROP INDEX idx_host_command_history_project_time;
DROP INDEX idx_host_auth_events_collected;

DROP INDEX idx_host_auth_events_host;
CREATE INDEX idx_host_auth_events_host_ts ON host_auth_events(host_id, ts_us);
DROP INDEX idx_host_auth_events_host_kind;
CREATE INDEX idx_host_auth_events_host_kind_ts ON host_auth_events(host_id, kind, ts_us);
DROP INDEX idx_host_auth_events_project;
CREATE INDEX idx_host_auth_events_project_ts ON host_auth_events(project_id, ts_us);
DROP INDEX idx_host_auth_events_ip;
CREATE INDEX idx_host_auth_events_ip_ts ON host_auth_events(project_id, remote_ip, ts_us) WHERE remote_ip <> '';
DROP INDEX idx_host_auth_events_user;
CREATE INDEX idx_host_auth_events_user_ts ON host_auth_events(project_id, username, ts_us) WHERE username <> '';
