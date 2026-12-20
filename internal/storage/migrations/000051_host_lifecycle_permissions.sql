-- Host lifecycle permissions (#441).
--
-- Approving, rejecting, archiving and restoring hosts, and upgrading
-- agents, were gated by the project admin role as a whole (a role had
-- to hold every permission of the builtin admin role). The operation
-- layer checks one permission per action, so they get their own:
--
--   hosts:manage   approve, reject, archive and restore hosts
--   hosts:upgrade  upgrade agents, one at a time or in batches
--
-- Both go to every role that holds every permission of the builtin
-- admin role now (admin itself and any custom role with its full set),
-- which is exactly the set the old gate let through, so nobody gains
-- or loses access. The second grant still sees the same set: the
-- first gave hosts:manage to admin and to all of those roles alike.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('hosts:manage',  'hosts', 'Approve, reject, archive and restore hosts.', CURRENT_TIMESTAMP),
    ('hosts:upgrade', 'hosts', 'Upgrade the agents of hosts.',                CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'hosts:manage' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'hosts:upgrade' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin' AND ap.perm_slug <> 'hosts:upgrade' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;
