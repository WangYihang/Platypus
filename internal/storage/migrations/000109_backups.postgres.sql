-- Backups (#585), see 000109_backups.sql.

CREATE TABLE backup_checks (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    path            TEXT NOT NULL DEFAULT '',
    unit            TEXT NOT NULL DEFAULT '',
    tag_key         TEXT NOT NULL DEFAULT '',
    tag_value       TEXT NOT NULL DEFAULT '',
    max_age_sec     BIGINT NOT NULL,
    min_size        BIGINT NOT NULL DEFAULT 0,
    age_only        BIGINT NOT NULL DEFAULT 0,
    updated_at_unix BIGINT NOT NULL,
    updated_by      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_backup_checks_project ON backup_checks(project_id);

CREATE TABLE backup_files (
    id           TEXT PRIMARY KEY,
    host_id      TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    check_id     TEXT NOT NULL REFERENCES backup_checks(id) ON DELETE CASCADE,
    path         TEXT NOT NULL,
    size         BIGINT NOT NULL,
    made_at_unix BIGINT NOT NULL,
    UNIQUE (host_id, check_id, made_at_unix, path)
);

CREATE INDEX idx_backup_files_check ON backup_files(check_id);

-- By the check, whose id is the name.
CREATE INDEX idx_host_audit_items_backups ON host_audit_items(name, host_id) WHERE kind = 'backups';

ALTER TABLE inventory_policies ADD COLUMN collect_backups BIGINT NOT NULL DEFAULT 1;

CREATE TRIGGER alert_source_backups_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'backups') EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_backups_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'backups') EXECUTE FUNCTION alert_source_bump();
