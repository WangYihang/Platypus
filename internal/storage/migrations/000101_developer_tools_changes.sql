-- Changes of the developer tools of a host (#453): a source of alert_sources,
-- as in 000099_environment_changes.sql.

CREATE TRIGGER alert_source_developer_tools_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'developer_tools' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_developer_tools_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'developer_tools' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
