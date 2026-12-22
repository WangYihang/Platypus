-- Host reports (#471): one row each, never changed. payload is the report
-- as JSON, in the encodings of host_env_snapshots; format is the version of
-- its shape. sections has the names of those in it as a JSON array, and
-- size_bytes is the size of payload.

CREATE TABLE host_reports (
    id               TEXT PRIMARY KEY,
    project_id       TEXT NOT NULL,
    host_id          TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    created_at_ms    BIGINT NOT NULL,
    created_by       TEXT NOT NULL,
    created_by_name  TEXT NOT NULL,
    commands         BIGINT NOT NULL,
    env_values       BIGINT NOT NULL,
    sections         TEXT NOT NULL,
    format           BIGINT NOT NULL,
    size_bytes       BIGINT NOT NULL,
    payload          TEXT NOT NULL,
    payload_encoding TEXT NOT NULL
);

CREATE INDEX idx_host_reports_host ON host_reports(host_id, created_at_ms, id);
CREATE INDEX idx_host_reports_created ON host_reports(created_at_ms);
