-- The user of the hosts that a role works as (#618, docs/design/run-as-user.md).
--
-- host_user: empty for the agent's own user, as for all roles before.
--
-- An older server beside this one does not know the column and would let such a
-- role run commands as root. So the permissions that the name changes
-- (storage.HostUserPermissions) are then not in role_permissions but here: the
-- older server sees a role without them and refuses. A later migration that
-- gives a permission by what a role holds has to look in both tables.

ALTER TABLE roles ADD COLUMN host_user TEXT NOT NULL DEFAULT '';

CREATE TABLE role_host_user_permissions (
    role_slug TEXT NOT NULL REFERENCES roles(slug) ON DELETE CASCADE,
    perm_slug TEXT NOT NULL REFERENCES permissions(slug) ON DELETE CASCADE,
    PRIMARY KEY (role_slug, perm_slug)
);

-- As whom a bulk task runs, a terminal ran, and somebody works on a host now.
ALTER TABLE bulk_tasks ADD COLUMN host_user TEXT NOT NULL DEFAULT '';
ALTER TABLE terminal_recordings ADD COLUMN host_user TEXT NOT NULL DEFAULT '';
ALTER TABLE host_work ADD COLUMN host_user TEXT NOT NULL DEFAULT '';
