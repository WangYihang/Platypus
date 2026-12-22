-- Package audit of a host (#451): its items are in host_audits and
-- host_audit_items (000085_host_audits.sql), its findings are sources of
-- alerts like those of the other kinds there.

ALTER TABLE inventory_policies ADD COLUMN collect_package_audit INTEGER NOT NULL DEFAULT 1;

CREATE TRIGGER alert_source_package_audit_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'package_audit' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_package_audit_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'package_audit' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
