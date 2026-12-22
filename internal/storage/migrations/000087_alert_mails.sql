-- alert_mails: how many mails the email channels of a project sent in the
-- hour (Unix hours) in which it sent the last one, one per recipient
-- (#544, docs/design/alerts.md).

CREATE TABLE alert_mails (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    hour       BIGINT NOT NULL,
    mails      BIGINT NOT NULL
);
