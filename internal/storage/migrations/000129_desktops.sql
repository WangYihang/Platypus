-- Remote desktops (#645, docs/design/remote-desktop.md).
--
-- projects: the project's switch, off by default, whether the clipboard is
-- carried, off too, and the ports of the hosts themselves where a desktop may
-- be, a JSON array of protocol:port.
--
-- desktops:open goes to the builtin role admin, and to every role that holds
-- all other permissions of admin but recordings:read-input, which upgrades give to
-- no other role. Operators get it from an administrator.

ALTER TABLE projects ADD COLUMN desktops_enabled BIGINT NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN desktop_clipboard BIGINT NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN desktop_ports TEXT NOT NULL DEFAULT '["vnc:5900"]';

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('desktops:open', 'desktops', 'Open the remote desktop of hosts, with mouse and keyboard.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'desktops:open' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin' AND ap.perm_slug NOT IN ('desktops:open', 'recordings:read-input') AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;
