-- PostgreSQL body of 000088_package_audit.sql.

ALTER TABLE inventory_policies ADD COLUMN collect_package_audit BIGINT NOT NULL DEFAULT 1;

CREATE TRIGGER alert_source_package_audit_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'package_audit') EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_package_audit_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'package_audit') EXECUTE FUNCTION alert_source_bump();
