-- What changed in the inventory of a host between two collections (#453,
-- docs/design/inventory-changes.md).
--
-- host_inventory_changes: seen_at_unix is when the collection was made that saw it,
-- after_at_unix the one before (0: not known), so it happened between them.
-- host_time_unix is what the host says. details is JSON: the fields that
-- differ, before and after. The value of an environment variable is never
-- in a row.
--
-- alert_sources.items is what was known of the items of a source (JSON of
-- internal/changes, compressed as items_encoding says), items_tag names its
-- content. items_at_unix is when it was collected, items_since_unix when
-- the first was, before which nothing was recorded.
--
-- Times are Unix seconds, as those of the inventory.

CREATE TABLE host_inventory_changes (
    id             TEXT PRIMARY KEY,
    host_id        TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id     TEXT NOT NULL,
    seen_at_unix   INTEGER NOT NULL,
    after_at_unix  INTEGER NOT NULL,
    host_time_unix INTEGER NOT NULL,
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
ALTER TABLE alert_sources ADD COLUMN items_at_unix INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_sources ADD COLUMN items_since_unix INTEGER NOT NULL DEFAULT 0;
