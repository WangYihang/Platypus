-- File integrity (#466, docs/design/file-integrity.md): the versions of the
-- files that a project watches on its hosts, and who accepted which.
--
-- The head of the last scan is in host_audits (000088). file_contents has each
-- content of a project once, whatever hosts and versions have it; the only way
-- to it is a version of a host that the caller may read. Password files and private keys
-- are never in it. A version is a state that a scan found; an unchanged scan
-- adds none.

ALTER TABLE inventory_policies ADD COLUMN collect_file_integrity INTEGER NOT NULL DEFAULT 1;

CREATE TABLE file_contents (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    hash       TEXT NOT NULL,
    size       INTEGER NOT NULL,
    encoding   TEXT NOT NULL DEFAULT '',
    body       TEXT NOT NULL,
    PRIMARY KEY (project_id, hash)
);

CREATE TABLE host_file_versions (
    id               TEXT PRIMARY KEY,
    host_id          TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id       TEXT NOT NULL,
    path             TEXT NOT NULL,
    severity         TEXT NOT NULL,
    seen_at_unix     INTEGER NOT NULL,
    after_at_unix    INTEGER NOT NULL DEFAULT 0,
    change           TEXT NOT NULL DEFAULT '',
    state            TEXT NOT NULL,
    state_hash       TEXT NOT NULL,
    content_hash     TEXT NOT NULL DEFAULT '',
    base_id          TEXT NOT NULL DEFAULT '',
    review           TEXT NOT NULL,
    reviewed_at_unix INTEGER NOT NULL DEFAULT 0,
    reviewed_by      TEXT NOT NULL DEFAULT '',
    note             TEXT NOT NULL DEFAULT '',
    package          TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_host_file_versions_path ON host_file_versions(host_id, path, id);
CREATE INDEX idx_host_file_versions_host ON host_file_versions(host_id, id);
CREATE INDEX idx_host_file_versions_open ON host_file_versions(project_id, path, state_hash) WHERE review = 'open';
CREATE INDEX idx_host_file_versions_content ON host_file_versions(content_hash, project_id);

CREATE TABLE host_files (
    host_id     TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    path        TEXT NOT NULL,
    current_id  TEXT NOT NULL,
    accepted_id TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (host_id, path)
);

CREATE TABLE file_watch (
    project_id      TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    entries         TEXT NOT NULL DEFAULT '[]',
    disabled        TEXT NOT NULL DEFAULT '[]',
    updated_at_unix INTEGER NOT NULL,
    updated_by      TEXT NOT NULL DEFAULT ''
);

-- Accepting a change is a permission of its own, for every role that holds all
-- that the builtin operator holds, as in 000060_recording_permissions.sql.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('inventory:accept', 'inventory', 'Accept changes of watched files.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'inventory:accept' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions op
        WHERE op.role_slug = 'operator'
          AND op.perm_slug <> 'inventory:accept'
          AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = op.perm_slug))
ON CONFLICT DO NOTHING;

-- Changes are a source of alerts, see 000073_alerts.sql.

CREATE TRIGGER alert_source_file_integrity_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'file_integrity' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_file_integrity_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'file_integrity' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
