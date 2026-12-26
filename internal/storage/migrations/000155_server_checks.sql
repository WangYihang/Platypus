-- What Admin, Server status shows of the server (#682, docs/design/server-status.md).
--
-- alert_channels.failing_since: the first error since a message arrived, Unix
-- milliseconds; 0 while it works, and for one that failed before this migration.
--
-- server_replicas.checks: what a replica last said of itself, such as how full
-- its disk is, a JSON list; checks_at: when, Unix milliseconds.
ALTER TABLE alert_channels ADD COLUMN failing_since BIGINT NOT NULL DEFAULT 0;
ALTER TABLE server_replicas ADD COLUMN checks TEXT NOT NULL DEFAULT '';
ALTER TABLE server_replicas ADD COLUMN checks_at BIGINT NOT NULL DEFAULT 0;
