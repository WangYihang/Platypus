-- Fleet-wide inventory search (#464): command history is searched per
-- project, newest first, optionally bounded in time.

CREATE INDEX idx_host_command_history_project_time
    ON host_command_history(project_id, occurred_at_unix, first_seen_at_unix);
