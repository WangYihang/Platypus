-- Host log and activity export permissions (#441).
--
-- Reading the log lines a host's agent forwards (agent and plugin
-- logs) was gated by the project admin role as a whole, downloading a
-- project's activity log by the project viewer role as a whole (a role
-- had to hold every permission of the builtin role). The operation
-- layer checks one permission per action:
--
--   hosts:logs       read the agent and plugin logs a host forwards (new)
--   activity:export  export the activity log (seeded by 000019 and held
--                    by admin, but never checked until now)
--
-- hosts:logs goes to every role that holds every permission of the
-- builtin admin role, activity:export to every role that holds every
-- permission of the builtin viewer role (operator and admin included):
-- exactly the sets the old gates let through, so nobody gains or loses
-- access. hosts:logs is granted first, so the viewer comparison does
-- not see it (viewer lacks it), and activity:export is not among
-- viewer's permissions, so the second grant sees the role sets the old
-- gates saw.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('hosts:logs', 'hosts', 'Read the agent and plugin logs hosts forward.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'hosts:logs' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin' AND ap.perm_slug <> 'hosts:logs' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'activity:export' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions vp
        WHERE vp.role_slug = 'viewer' AND vp.perm_slug <> 'activity:export' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = vp.perm_slug))
ON CONFLICT DO NOTHING;
