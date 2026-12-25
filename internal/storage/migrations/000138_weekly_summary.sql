-- A weekly summary to a channel (#654, docs/design/weekly-summary.md).
--
-- alert_channels.summary: when, as the JSON of a schedule, '' for never.
-- summary_next_at is the next time in Unix milliseconds, 0 without one.
-- alert_deliveries.summary: what the message says, as JSON, '' for others.

ALTER TABLE alert_channels ADD COLUMN summary TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_channels ADD COLUMN summary_next_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE alert_deliveries ADD COLUMN summary TEXT NOT NULL DEFAULT '';
