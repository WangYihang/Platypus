-- Terminal recording permissions (#441).
--
-- Listing, reading and downloading a project's terminal recordings was
-- gated by the project viewer role as a whole, renaming and deleting
-- them by the project operator role as a whole (a role had to hold
-- every permission of the builtin role). The operation layer checks one
-- permission per action, so they get their own:
--
--   recordings:read    list recordings, read their metadata, download
--                      their casts
--   recordings:manage  rename and delete recordings
--
-- recordings:read goes to every role that holds every permission of the
-- builtin viewer role, recordings:manage to every role that holds every
-- permission of the builtin operator role: exactly the sets the old
-- gates let through, so nobody gains or loses access. The comparisons
-- leave out the permissions this migration adds, so each grant sees the
-- role sets the old gates saw.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('recordings:read',   'recordings', 'List terminal recordings, read and download them.', CURRENT_TIMESTAMP),
    ('recordings:manage', 'recordings', 'Rename and delete terminal recordings.',            CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'recordings:read' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions vp
        WHERE vp.role_slug = 'viewer'
          AND vp.perm_slug NOT LIKE 'recordings:%'
          AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = vp.perm_slug))
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'recordings:manage' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions op
        WHERE op.role_slug = 'operator'
          AND op.perm_slug NOT LIKE 'recordings:%'
          AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = op.perm_slug))
ON CONFLICT DO NOTHING;
