-- Hardware, kernel modules and boot health of a host (#449). The head and the
-- items are in host_audits and host_audit_items (000088), the findings in
-- host_inventory_findings (000074).

ALTER TABLE inventory_policies ADD COLUMN collect_hardware INTEGER NOT NULL DEFAULT 1;

-- Its findings are a source of alerts, as in 000088_host_audits.sql.

CREATE TRIGGER alert_source_hardware_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'hardware' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_hardware_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'hardware' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
