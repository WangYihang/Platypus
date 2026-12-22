-- PostgreSQL body of 000093_devtools_git.sql (BIGINT columns, trigger
-- function of the baseline).

ALTER TABLE inventory_policies ADD COLUMN collect_developer_tools BIGINT NOT NULL DEFAULT 1;
ALTER TABLE inventory_policies ADD COLUMN collect_git_repositories BIGINT NOT NULL DEFAULT 1;

CREATE TRIGGER alert_source_git_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'git_repositories') EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_git_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'git_repositories') EXECUTE FUNCTION alert_source_bump();
