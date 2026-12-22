-- Uploads in parts (#565): one row beside the file_transfers row of an
-- upload that has not ended. It is deleted when the upload ends, and with
-- the transfer. No contents: received is how much the agent has, chain
-- the checksum over it (hex). state is open, finishing or target_changed;
-- target_* describe the file found in the last case, error why the last
-- try to finish failed.
CREATE TABLE file_uploads (
    transfer_id       TEXT PRIMARY KEY REFERENCES file_transfers(id) ON DELETE CASCADE,
    file_name         TEXT NOT NULL,
    part_size         BIGINT NOT NULL,
    received          BIGINT NOT NULL,
    chain             TEXT NOT NULL,
    state             TEXT NOT NULL,
    error             TEXT NOT NULL,
    target_size       BIGINT NOT NULL,
    target_mtime_ms   BIGINT NOT NULL,
    keep_ms           BIGINT NOT NULL,
    last_active_at_ms BIGINT NOT NULL,
    expires_at_ms     BIGINT NOT NULL
);

CREATE INDEX idx_file_uploads_expires ON file_uploads(expires_at_ms);
