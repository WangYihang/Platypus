-- PostgreSQL body of 000063_host_annotations.sql (BIGINT unix columns;
-- see that file for what the tables mean).

CREATE TABLE host_notes (
    host_id         TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id      TEXT NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    updated_by      TEXT NOT NULL DEFAULT '',
    updated_at_unix BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE host_tags (
    host_id         TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id      TEXT NOT NULL,
    key             TEXT NOT NULL,
    value           TEXT NOT NULL DEFAULT '',
    created_by      TEXT NOT NULL DEFAULT '',
    created_at_unix BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (host_id, key)
);

CREATE INDEX idx_host_tags_project_key ON host_tags(project_id, key, value);

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('hosts:annotate', 'hosts', 'Edit a host''s notes and tags.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'hosts:annotate' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin' AND ap.perm_slug <> 'hosts:annotate' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;
