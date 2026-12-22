-- PostgreSQL body of 000100_developer_tools_changes.sql.

CREATE TRIGGER alert_source_developer_tools_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'developer_tools') EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_developer_tools_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'developer_tools') EXECUTE FUNCTION alert_source_bump();
