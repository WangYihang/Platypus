-- PostgreSQL body of 000050_host_metrics_snapshots.sql (DOUBLE PRECISION / BIGINT).
--
-- Latest resource-usage snapshot per host, refreshed on every SysInfo
-- call. One row per host; the presence notifier reads it when building
-- Feishu online/offline cards. Values are nullable because an agent may
-- be unable to collect one metric (restricted /proc, missing df, ...).
CREATE TABLE host_metrics_snapshots (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    cpu_percent       DOUBLE PRECISION,
    mem_used_bytes    BIGINT,
    mem_total_bytes   BIGINT,
    disk_used_bytes   BIGINT,
    disk_total_bytes  BIGINT,
    sampled_at_unix   BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_metrics_snapshots_project
    ON host_metrics_snapshots(project_id);
