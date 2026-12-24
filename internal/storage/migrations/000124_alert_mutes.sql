-- Mutes (#614, docs/design/alert-mutes.md): messages about alerts that are held
-- back from starts_at until ends_at.
--
-- host_id or tag (a key, or key=value) says which hosts, all when both are '',
-- and rule_id which rule, all when it is ''. Neither is a foreign key: a mute goes
-- on, and stays in the list, when its host or rule is deleted. ended_by is who ended it early.
--
-- Times are Unix milliseconds.

CREATE TABLE alert_mutes (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    host_id    TEXT NOT NULL DEFAULT '',
    tag        TEXT NOT NULL DEFAULT '',
    rule_id    TEXT NOT NULL DEFAULT '',
    starts_at  BIGINT NOT NULL,
    ends_at    BIGINT NOT NULL,
    reason     TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    ended_by   TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_alert_mutes_project ON alert_mutes(project_id, ends_at, id);
