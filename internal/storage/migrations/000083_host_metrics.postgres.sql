-- PostgreSQL body of 000083_host_metrics.sql (no WITHOUT ROWID).
--
-- Resource usage of hosts over time (#553): a row per host and minute,
-- and one per hour for the long term. at_unix is the start of the minute
-- or hour. Percentages are in tenths, load in hundredths, rx and tx in
-- bytes a second; NULL is what the host could not report. disks is a JSON
-- object of mount points and tenths of a percent.
-- They replace machine_stats (000044), which nothing ever wrote. It is
-- dropped in a later release: an older replica may still read it.

CREATE TABLE host_metrics_minutes (
    host_id    TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    at_unix    BIGINT NOT NULL,
    cpu_avg    SMALLINT,
    cpu_max    SMALLINT,
    memory_avg SMALLINT,
    memory_max SMALLINT,
    swap_avg   SMALLINT,
    swap_max   SMALLINT,
    load_avg   BIGINT,
    load_max   BIGINT,
    rx_avg     BIGINT,
    rx_max     BIGINT,
    tx_avg     BIGINT,
    tx_max     BIGINT,
    disks      TEXT,
    PRIMARY KEY (host_id, at_unix)
);

CREATE TABLE host_metrics_hours (
    host_id    TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    at_unix    BIGINT NOT NULL,
    cpu_avg    SMALLINT,
    cpu_max    SMALLINT,
    memory_avg SMALLINT,
    memory_max SMALLINT,
    swap_avg   SMALLINT,
    swap_max   SMALLINT,
    load_avg   BIGINT,
    load_max   BIGINT,
    rx_avg     BIGINT,
    rx_max     BIGINT,
    tx_avg     BIGINT,
    tx_max     BIGINT,
    disks      TEXT,
    PRIMARY KEY (host_id, at_unix)
);

-- The switch of the inventory policy (000052).
ALTER TABLE inventory_policies ADD COLUMN collect_metrics BIGINT NOT NULL DEFAULT 1;
