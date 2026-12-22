-- PostgreSQL body of 000078_alert_finding_kinds.sql (trigger function). See
-- that file for what it does.

INSERT INTO alert_sources (host_id, source, project_id, rev)
    SELECT host_id, kind, project_id, 1 FROM host_inventory_status
    WHERE kind IN ('autostart', 'containers') AND last_success_unix > 0;

CREATE TRIGGER alert_source_findings_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind IN ('autostart', 'containers')) EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_findings_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind IN ('autostart', 'containers')) EXECUTE FUNCTION alert_source_bump();
