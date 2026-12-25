-- platypus:contract alert_channels accepts NULL project_id; older servers cannot scan a channel of the whole server
--
-- See 000142_server_channels.sql. PostgreSQL needs no new table.

ALTER TABLE alert_channels ALTER COLUMN project_id DROP NOT NULL;
ALTER TABLE alert_channels ADD COLUMN least_severity TEXT NOT NULL DEFAULT '';
ALTER TABLE event_notices ADD COLUMN project_id TEXT NOT NULL DEFAULT '';

DROP TABLE alert_mails;
CREATE TABLE alert_mails (
    project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,
    hour       BIGINT NOT NULL,
    mails      BIGINT NOT NULL
);

CREATE UNIQUE INDEX idx_alert_mails_project ON alert_mails ((COALESCE(project_id, '')));
