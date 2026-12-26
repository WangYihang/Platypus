-- Indexes of which another one has all, and one for two (#560 went before).
--
-- An activity's target was in two indexes that began with its type. A search
-- for the id alone, as after the stop of a host, read all activities by time.
-- One index that begins with the id does for all three: 69 MB, not 160 MB,
-- with 1,000 hosts and a year of data.
--
-- The others are the beginning of another index, or the same as the primary key.

-- The pages of the command history sort the entries of one second themselves. Their
-- indexes had the entry's number and id for that, which was most of their size.
CREATE INDEX idx_host_command_history_host_at ON host_command_history(host_id, occurred_at_unix, first_seen_at_unix);
CREATE INDEX idx_host_command_history_project_at ON host_command_history(project_id, occurred_at_unix, first_seen_at_unix);
DROP INDEX idx_host_command_history_host_order;
DROP INDEX idx_host_command_history_project_order;

CREATE INDEX idx_activities_target_at ON activities(target_id, target_type, at, id);
DROP INDEX idx_activities_target;
DROP INDEX idx_activities_target_time;

DROP INDEX idx_sessions_host;
DROP INDEX idx_alert_deliveries_channel;
DROP INDEX idx_issued_certs_project_serial;
DROP INDEX idx_machine_stats_gc;
DROP INDEX idx_mesh_link_stats_gc;
