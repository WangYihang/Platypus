-- Plugin and host security permissions (#441).
--
-- Managing a host's plugins (list, logs, compatibility, install,
-- remove, enable) was gated by the project admin role as a whole, and
-- refreshing the marketplace index by the global admin role; running a
-- security scan or a config audit by the project operator role as a
-- whole (a role had to hold every permission of the builtin role). The
-- operation layer checks one permission per action, so they get their
-- own:
--
--   plugins:read    list a host's plugins, read their logs and its
--                   plugin compatibility report
--   plugins:manage  install, remove, enable and disable plugins;
--                   refresh the marketplace index
--   hosts:scan      run security scans and config audits
--
-- The plugin permissions go to every role that holds every permission
-- of the builtin admin role, hosts:scan to every role that holds every
-- permission of the builtin operator role (admin included): exactly
-- the sets the old gates let through, so nobody gains or loses access.
-- The comparisons leave out the permissions this migration adds and the
-- inventory ones (000052-000055, derived from permissions compared
-- here), so each grant sees the role sets the old gates saw.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('plugins:read',   'plugins', 'List the plugins of hosts, read their logs and compatibility.', CURRENT_TIMESTAMP),
    ('plugins:manage', 'plugins', 'Install, remove, enable and disable plugins on hosts.',          CURRENT_TIMESTAMP),
    ('hosts:scan',     'hosts',   'Run security scans and config audits on hosts.',                 CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, p.slug FROM roles r, permissions p
    WHERE p.slug IN ('plugins:read', 'plugins:manage')
      AND NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin'
          AND ap.perm_slug NOT IN ('plugins:read', 'plugins:manage', 'hosts:scan')
          AND ap.perm_slug NOT LIKE 'inventory:%'
          AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'hosts:scan' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'operator'
          AND ap.perm_slug NOT IN ('plugins:read', 'plugins:manage', 'hosts:scan')
          AND ap.perm_slug NOT LIKE 'inventory:%'
          AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;
