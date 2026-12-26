-- PostgreSQL body of 000158_fewer_indexes.sql, and an index for the search in
-- commands: it finds the entries that have all groups of three letters of the
-- text. A search for a rare text read the whole command history before. It takes
-- 108 MB for 1.5 million entries. 100 new ones take 3.4 ms with it, 1.9 without;
-- the first inventories of 1,000 new hosts ended 3 % later.
-- If the user may not create the extension, the search works as before, and the
-- server says at each start what to do (warnSlowSearch).
--
-- The new indexes come first: while they are built, other servers still read.

DO $$
BEGIN
    CREATE EXTENSION IF NOT EXISTS pg_trgm;
    CREATE INDEX idx_host_command_history_command ON host_command_history USING gin (LOWER(command) gin_trgm_ops);
    -- Else PostgreSQL takes every text for a rare one, and a common one takes three times as long.
    ANALYZE host_command_history;
EXCEPTION
    -- No right to create it, not installed, not allowed by the provider, or in a schema that is not searched.
    WHEN insufficient_privilege OR undefined_file OR feature_not_supported OR undefined_object THEN NULL;
END $$;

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
