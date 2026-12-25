-- platypus:contract alert_channels accepts NULL project_id; older servers cannot scan a channel of the whole server
--
-- Channels for the whole server (#673, docs/design/unified-messages.md).
--
-- alert_channels.project_id: NULL for a channel of the server, which is told
-- of all projects. least_severity: from which severity on such a channel gets
-- alerts, '' for none; the others get those of their rules.
--
-- event_notices.project_id: where it happened, '' in older rows, which are all
-- of the project of their channel.
--
-- alert_mails.project_id: NULL for the mails of the server's channels. The
-- table counts the mails of an hour, so it starts again.
--
-- SQLite cannot drop NOT NULL in place, so the table is rebuilt, as in 000049.

CREATE TABLE alert_channels_new (
    id              TEXT PRIMARY KEY,
    project_id      TEXT REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL,
    target          TEXT NOT NULL,
    setting_names   TEXT NOT NULL,
    settings        TEXT NOT NULL,
    enabled         BIGINT NOT NULL,
    next_send_at    BIGINT NOT NULL DEFAULT 0,
    last_ok_at      BIGINT NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    last_error_at   BIGINT NOT NULL DEFAULT 0,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    updated_by      TEXT NOT NULL DEFAULT '',
    updated_at      BIGINT NOT NULL,
    host_events     BIGINT NOT NULL DEFAULT 0,
    events          TEXT NOT NULL DEFAULT '',
    language        TEXT NOT NULL DEFAULT 'en-US',
    summary         TEXT NOT NULL DEFAULT '',
    summary_next_at BIGINT NOT NULL DEFAULT 0,
    time_zone       TEXT NOT NULL DEFAULT 'UTC',
    least_severity  TEXT NOT NULL DEFAULT ''
);

INSERT INTO alert_channels_new (
    id, project_id, name, kind, target, setting_names, settings, enabled, next_send_at, last_ok_at, last_error, last_error_at,
    created_by, created_at, updated_by, updated_at, host_events, events, language, summary, summary_next_at, time_zone
)
SELECT id, project_id, name, kind, target, setting_names, settings, enabled, next_send_at, last_ok_at, last_error, last_error_at,
       created_by, created_at, updated_by, updated_at, host_events, events, language, summary, summary_next_at, time_zone
  FROM alert_channels;

DROP TABLE alert_channels;
ALTER TABLE alert_channels_new RENAME TO alert_channels;

CREATE INDEX idx_alert_channels_project ON alert_channels(project_id, created_at, id);

ALTER TABLE event_notices ADD COLUMN project_id TEXT NOT NULL DEFAULT '';

DROP TABLE alert_mails;
CREATE TABLE alert_mails (
    project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,
    hour       BIGINT NOT NULL,
    mails      BIGINT NOT NULL
);

CREATE UNIQUE INDEX idx_alert_mails_project ON alert_mails ((COALESCE(project_id, '')));
