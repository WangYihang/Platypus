-- PostgreSQL body of 000098_environment_changes.sql.

ALTER TABLE host_inventory_status ADD COLUMN collector TEXT NOT NULL DEFAULT '';

CREATE TRIGGER alert_source_environment_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'environment') EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_environment_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'environment') EXECUTE FUNCTION alert_source_bump();
