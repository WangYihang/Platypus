-- PostgreSQL body of 000092_hardware_inventory.sql (BIGINT column, trigger
-- function of the baseline).

ALTER TABLE inventory_policies ADD COLUMN collect_hardware BIGINT NOT NULL DEFAULT 1;

CREATE TRIGGER alert_source_hardware_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'hardware') EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_hardware_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'hardware') EXECUTE FUNCTION alert_source_bump();
