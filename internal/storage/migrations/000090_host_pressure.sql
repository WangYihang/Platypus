-- What hosts waited for, and what ran out of memory (#450). The pressure
-- is the time in which something waited, in tenths of a percent. services
-- is a JSON list of what used most in a busy minute; hours have none.

ALTER TABLE host_metrics_minutes ADD COLUMN cpu_pressure_avg SMALLINT;
ALTER TABLE host_metrics_minutes ADD COLUMN cpu_pressure_max SMALLINT;
ALTER TABLE host_metrics_minutes ADD COLUMN memory_pressure_avg SMALLINT;
ALTER TABLE host_metrics_minutes ADD COLUMN memory_pressure_max SMALLINT;
ALTER TABLE host_metrics_minutes ADD COLUMN io_pressure_avg SMALLINT;
ALTER TABLE host_metrics_minutes ADD COLUMN io_pressure_max SMALLINT;
ALTER TABLE host_metrics_minutes ADD COLUMN services TEXT;

ALTER TABLE host_metrics_hours ADD COLUMN cpu_pressure_avg SMALLINT;
ALTER TABLE host_metrics_hours ADD COLUMN cpu_pressure_max SMALLINT;
ALTER TABLE host_metrics_hours ADD COLUMN memory_pressure_avg SMALLINT;
ALTER TABLE host_metrics_hours ADD COLUMN memory_pressure_max SMALLINT;
ALTER TABLE host_metrics_hours ADD COLUMN io_pressure_avg SMALLINT;
ALTER TABLE host_metrics_hours ADD COLUMN io_pressure_max SMALLINT;
ALTER TABLE host_metrics_hours ADD COLUMN services TEXT;

-- Processes the kernel ended for lack of memory. id is unique on its host.
-- at and received_at, when the server heard of it, are Unix milliseconds.
-- kills is above 0 when the host only knows how many there were.
CREATE TABLE host_oom_kills (
    host_id       TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    id            TEXT NOT NULL,
    at            BIGINT NOT NULL,
    received_at   BIGINT NOT NULL,
    process       TEXT NOT NULL,
    pid           BIGINT NOT NULL,
    memory_bytes  BIGINT NOT NULL,
    service       TEXT NOT NULL,
    container     BIGINT NOT NULL,
    service_limit BIGINT NOT NULL,
    kills         BIGINT NOT NULL,
    PRIMARY KEY (host_id, id)
);
