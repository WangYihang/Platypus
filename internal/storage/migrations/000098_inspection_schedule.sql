-- When inspections run and what channels hear of it (#470,
-- docs/design/inspections.md).
--
-- inspections.schedule: JSON of the days, time and time zone, '' when it
-- runs only by hand.
--
-- inspections.next_run_at: when the next run is due, in Unix milliseconds,
-- 0 without a schedule.
--
-- inspections.only_new_failures: whether channels hear only of runs in which
-- something fails that did not fail before.

ALTER TABLE inspections ADD COLUMN schedule TEXT NOT NULL DEFAULT '';
ALTER TABLE inspections ADD COLUMN next_run_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE inspections ADD COLUMN only_new_failures BIGINT NOT NULL DEFAULT 0;

CREATE INDEX idx_inspections_due ON inspections(next_run_at) WHERE next_run_at > 0;
