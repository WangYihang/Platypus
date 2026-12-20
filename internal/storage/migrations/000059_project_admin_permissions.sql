-- Project secret permission and schedule refusals (#441).
--
-- A project's secrets were managed by the project admin role as a
-- whole (a role had to hold every permission of the builtin admin
-- role). The operation layer checks one permission per action:
--
--   projects:secrets  list, create and revoke a project's secrets (new)
--
-- It goes to every role that holds every permission of the builtin
-- admin role: exactly the set the old gate let through, so nobody gains
-- or loses access.
--
-- A schedule whose creator may no longer start its jobs is disabled
-- when it fires; disabled_reason says why, for the UI.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('projects:secrets', 'projects', 'List, create and revoke a project''s secrets.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'projects:secrets' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin' AND ap.perm_slug <> 'projects:secrets' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;

ALTER TABLE resumable_job_schedules ADD COLUMN disabled_reason TEXT NOT NULL DEFAULT '';
