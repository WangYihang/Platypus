-- PostgreSQL body of 000095_inventory_changes.sql (BIGINT columns).

CREATE TABLE host_inventory_changes (
    id             TEXT PRIMARY KEY,
    host_id        TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id     TEXT NOT NULL,
    seen_at_unix   BIGINT NOT NULL,
    after_at_unix  BIGINT NOT NULL,
    host_time_unix BIGINT NOT NULL,
    kind           TEXT NOT NULL,
    item           TEXT NOT NULL,
    change         TEXT NOT NULL,
    item_key       TEXT NOT NULL,
    title          TEXT NOT NULL,
    username       TEXT NOT NULL DEFAULT '',
    place          TEXT NOT NULL DEFAULT '',
    severity       TEXT NOT NULL,
    details        TEXT NOT NULL DEFAULT '[]'
);

CREATE INDEX idx_host_inventory_changes_host ON host_inventory_changes(host_id, seen_at_unix, id);
CREATE INDEX idx_host_inventory_changes_project ON host_inventory_changes(project_id, seen_at_unix, id);
CREATE INDEX idx_host_inventory_changes_seen ON host_inventory_changes(seen_at_unix);

ALTER TABLE alert_sources ADD COLUMN items TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_sources ADD COLUMN items_encoding TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_sources ADD COLUMN items_tag TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_sources ADD COLUMN items_at_unix BIGINT NOT NULL DEFAULT 0;
ALTER TABLE alert_sources ADD COLUMN items_since_unix BIGINT NOT NULL DEFAULT 0;
