-- Backups (#585, docs/design/ops-plugins.md): what a project expects to find on
-- its hosts, and the newest file of each check over time.
--
-- A check has a path, which may have * in it, or the name of a systemd unit. It
-- applies to the hosts with the tag, or without one to all of the project. How it
-- went on a host is in host_audit_items (000088), what is wrong in host_problems
-- (000109). backup_files has a row for each new newest file, or good run of a unit;
-- they are kept unless inventory.backup_history_retention_days says otherwise.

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

-- A source of alerts, see 000073_alerts.sql.

CREATE TRIGGER alert_source_backups_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'backups' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_backups_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'backups' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
