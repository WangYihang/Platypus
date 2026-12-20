-- PostgreSQL body of 000053_inventory_storage.sql (BIGINT columns).
--
-- host_env_snapshots: payload may now be stored compressed.
-- payload_encoding '' is plain JSON (every row written before this
-- migration, and rows written by an older server during a rolling
-- upgrade); 'gzip+base64' is gzip-compressed JSON in base64.
-- content_hash is a hash of the snapshot content without its
-- collection time: a collection that finds the same content only
-- refreshes the timestamps instead of rewriting the payload.
-- raw_bytes is the uncompressed payload size, for metrics.
--
-- host_command_history: indexes for the retention sweep (entries not
-- seen for N days) and the per-host row cap (oldest-seen first).

ALTER TABLE host_env_snapshots ADD COLUMN payload_encoding TEXT NOT NULL DEFAULT '';
ALTER TABLE host_env_snapshots ADD COLUMN content_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE host_env_snapshots ADD COLUMN raw_bytes BIGINT NOT NULL DEFAULT 0;

CREATE INDEX idx_host_command_history_last_seen
    ON host_command_history(last_seen_at_unix);

CREATE INDEX idx_host_command_history_host_seen
    ON host_command_history(host_id, last_seen_at_unix);
