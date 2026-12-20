-- PostgreSQL body of 000054_inventory_schedule.sql (BIGINT columns).
--
-- inventory_policies gains per-kind switches for automatic (connect-
-- time and scheduled) collection: 1 collects, 0 does not. Manual
-- "Collect now" still works while a switch is off; mode 'disabled'
-- still stops every collection.
--
-- host_inventory_status keeps, per host and kind ('environment',
-- 'command_history'), the outcome of the last collection attempt so
-- the scheduler can space runs and back off after failures, and the
-- UI can show last / next collection.

ALTER TABLE inventory_policies ADD COLUMN collect_env BIGINT NOT NULL DEFAULT 1;
ALTER TABLE inventory_policies ADD COLUMN collect_history BIGINT NOT NULL DEFAULT 1;

CREATE TABLE host_inventory_status (
    host_id              TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    kind                 TEXT NOT NULL,
    project_id           TEXT NOT NULL,
    last_attempt_unix    BIGINT NOT NULL DEFAULT 0,
    last_success_unix    BIGINT NOT NULL DEFAULT 0,
    last_error           TEXT NOT NULL DEFAULT '',
    last_trigger         TEXT NOT NULL DEFAULT '',
    consecutive_failures BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (host_id, kind)
);
