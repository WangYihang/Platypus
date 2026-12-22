-- Developer tools (#452) and Git repositories (#448) of a host. The heads and
-- the items are in host_audits and host_audit_items (000088), the findings
-- about repositories in host_inventory_findings (000074).

ALTER TABLE inventory_policies ADD COLUMN collect_developer_tools INTEGER NOT NULL DEFAULT 1;
ALTER TABLE inventory_policies ADD COLUMN collect_git_repositories INTEGER NOT NULL DEFAULT 1;

-- These findings are a source of alerts, as in 000088_host_audits.sql.

CREATE TRIGGER alert_source_git_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'git_repositories' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_git_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'git_repositories' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
