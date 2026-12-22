-- Alerts on the findings of host_inventory_findings (#467): each kind in
-- there is a source of alert_sources, see 000073_alerts.sql. The rows seeded
-- here make what is stored now the first baseline.

INSERT INTO alert_sources (host_id, source, project_id, rev)
    SELECT host_id, kind, project_id, 1 FROM host_inventory_status
    WHERE kind IN ('autostart', 'containers') AND last_success_unix > 0;

CREATE TRIGGER alert_source_findings_insert AFTER INSERT ON host_inventory_status
WHEN new.kind IN ('autostart', 'containers') BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_findings_update AFTER UPDATE ON host_inventory_status
WHEN new.kind IN ('autostart', 'containers') BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
