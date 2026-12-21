-- PostgreSQL body of 000068_plugin_publishers.sql (BIGINT flag and
-- unix columns; see that file for what the table and the setting
-- mean).

CREATE TABLE plugin_publishers (
    key_id             TEXT PRIMARY KEY,
    pubkey             TEXT NOT NULL DEFAULT '',
    name               TEXT NOT NULL DEFAULT '',
    trusted            BIGINT NOT NULL DEFAULT 0 CHECK (trusted IN (0, 1)),
    first_seen_at_unix BIGINT NOT NULL DEFAULT 0,
    first_seen_by      TEXT NOT NULL DEFAULT '',
    decided_at_unix    BIGINT NOT NULL DEFAULT 0,
    decided_by         TEXT NOT NULL DEFAULT ''
);

INSERT INTO admin_settings (key, value, updated_at, updated_by)
    SELECT 'plugins.allow_unknown_publishers', 'true', CURRENT_TIMESTAMP, u.id FROM users u
    WHERE EXISTS (SELECT 1 FROM projects) OR EXISTS (SELECT 1 FROM hosts)
    ORDER BY u.created_at, u.id
    LIMIT 1
ON CONFLICT DO NOTHING;
