-- Latest resource-usage snapshot per host, refreshed on every SysInfo
-- call. One row per host; the presence notifier reads it when building
-- Feishu online/offline cards. Values are nullable because an agent may
-- be unable to collect one metric (restricted /proc, missing df, ...).
CREATE TABLE host_metrics_snapshots (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    cpu_percent       REAL,
    mem_used_bytes    INTEGER,
    mem_total_bytes   INTEGER,
    disk_used_bytes   INTEGER,
    disk_total_bytes  INTEGER,
    sampled_at_unix   INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_metrics_snapshots_project
    ON host_metrics_snapshots(project_id);
