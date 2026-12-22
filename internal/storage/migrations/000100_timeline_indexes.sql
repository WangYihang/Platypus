-- Indexes of a host's timeline (#468, docs/design/host-timeline.md): it reads
-- the newest rows of each source before a time.

CREATE INDEX idx_sessions_host_connected ON sessions(host_id, connected_at, id);
CREATE INDEX idx_sessions_host_disconnected ON sessions(host_id, disconnected_at, id) WHERE disconnected_at IS NOT NULL;
CREATE INDEX idx_alerts_host_opened ON alerts(host_id, opened_at, id);

-- Without the views of a host's pages, which are most of its rows.
CREATE INDEX idx_activities_target_time ON activities(target_type, target_id, at, id) WHERE coalesce_key IS NULL;
