-- New passwords have at least 12 characters by default (#708). A deployment that
-- already has projects or hosts when this runs keeps 8, so that its scripts go on
-- working; an administrator can raise it. The row belongs to the first user, as
-- in 000068.

INSERT INTO admin_settings (key, value, updated_at, updated_by)
    SELECT 'auth.min_password_length', '8', CURRENT_TIMESTAMP, u.id FROM users u
    WHERE EXISTS (SELECT 1 FROM projects) OR EXISTS (SELECT 1 FROM hosts)
    ORDER BY u.created_at, u.id
    LIMIT 1
ON CONFLICT DO NOTHING;
