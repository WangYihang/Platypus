-- What was typed in a recorded session has a permission of its own.
--
-- recordings:read-input goes to the builtin role admin only. Other roles do
-- not get it by themselves, not even those that hold all else of admin; the
-- check for "all of admin" leaves it out (authz.RoleHasAllOf).

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('recordings:read-input', 'recordings', 'Read what was typed in recorded sessions, also passwords.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug) VALUES ('admin', 'recordings:read-input')
ON CONFLICT DO NOTHING;
