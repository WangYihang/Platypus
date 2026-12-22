-- The mesh is off in a new deployment (#569). One that exists already keeps
-- it on. Only where a user can own the row: admin_settings.updated_by
-- references users.
INSERT INTO admin_settings (key, value, updated_at, updated_by)
    SELECT 'mesh.enabled', 'true', CURRENT_TIMESTAMP, u.id FROM users u
    WHERE EXISTS (SELECT 1 FROM projects) OR EXISTS (SELECT 1 FROM hosts)
    ORDER BY u.created_at, u.id
    LIMIT 1
ON CONFLICT DO NOTHING;
