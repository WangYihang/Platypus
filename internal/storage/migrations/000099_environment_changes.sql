-- Changes of the environment of a host (#453, docs/design/inventory-changes.md).
--
-- The environment is a source of alert_sources, see 000073_alerts.sql.
-- host_inventory_status.collector is the version of the plugin that made the
-- last collection: another one starts the comparison again, since it may
-- report more.

ALTER TABLE host_inventory_status ADD COLUMN collector TEXT NOT NULL DEFAULT '';

CREATE TRIGGER alert_source_environment_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'environment' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_environment_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'environment' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
