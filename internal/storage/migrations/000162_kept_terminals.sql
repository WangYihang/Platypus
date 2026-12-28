-- Shells that go on when the browser goes away (#695,
-- docs/design/terminal-stays.md).
--
-- kept: 1 for a terminal that does not end with its connection. shell is the
-- one that started; container_id and container are where, if not on the host
-- itself. detached_at: since when no browser has it, in Unix milliseconds; 0
-- while one does.

ALTER TABLE host_work ADD COLUMN kept BIGINT NOT NULL DEFAULT 0;
ALTER TABLE host_work ADD COLUMN shell TEXT NOT NULL DEFAULT '';
ALTER TABLE host_work ADD COLUMN container_id TEXT NOT NULL DEFAULT '';
ALTER TABLE host_work ADD COLUMN container TEXT NOT NULL DEFAULT '';
ALTER TABLE host_work ADD COLUMN detached_at BIGINT NOT NULL DEFAULT 0;
