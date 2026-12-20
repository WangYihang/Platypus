-- PostgreSQL body of 000052_inventory_access.sql (BIGINT columns).
--
-- 1. Permissions. Reading a host's environment inventory, its
--    unredacted values, its command history, refreshing it and
--    changing its policy become separate permissions, so a project
--    role can see that an inventory exists without seeing the secrets
--    in it. Builtin defaults: viewer reads masked values only;
--    operator also reads values and history and refreshes; admin
--    also sets the policy.
--
--    Existing roles keep what they could do before, mapped from the
--    permissions that used to gate the routes: every role with
--    hosts:read could read the inventory, a role with hosts:exec
--    (the operator tier) could also refresh it, and a role with
--    projects:settings (the admin tier) gets the policy. The one
--    deliberate narrowing: roles with hosts:read but not hosts:exec
--    (builtin viewer) no longer see unredacted values or history.
--
-- 2. inventory_policies: per-project (host_id = '') and per-host
--    collection and redaction policy. No row means the default:
--    mode 'full' (collect, show values to callers allowed to see
--    them) with no name patterns.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('inventory:read',    'inventory', 'View host environment inventories with values masked.',            CURRENT_TIMESTAMP),
    ('inventory:secrets', 'inventory', 'View unredacted environment variable values in host inventories.', CURRENT_TIMESTAMP),
    ('inventory:history', 'inventory', 'View recorded shell command history of hosts.',                    CURRENT_TIMESTAMP),
    ('inventory:refresh', 'inventory', 'Collect host environment and command history on demand.',          CURRENT_TIMESTAMP),
    ('inventory:policy',  'inventory', 'Change host inventory collection and redaction policies.',         CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT role_slug, 'inventory:read' FROM role_permissions WHERE perm_slug = 'hosts:read'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT role_slug, 'inventory:secrets' FROM role_permissions WHERE perm_slug = 'hosts:exec'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT role_slug, 'inventory:history' FROM role_permissions WHERE perm_slug = 'hosts:exec'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT role_slug, 'inventory:refresh' FROM role_permissions WHERE perm_slug = 'hosts:exec'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT role_slug, 'inventory:policy' FROM role_permissions WHERE perm_slug = 'projects:settings'
ON CONFLICT DO NOTHING;

CREATE TABLE inventory_policies (
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    host_id         TEXT NOT NULL DEFAULT '',
    mode            TEXT NOT NULL DEFAULT 'full',
    redact_patterns TEXT NOT NULL DEFAULT '',
    updated_at_unix BIGINT NOT NULL,
    updated_by      TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (project_id, host_id)
);
