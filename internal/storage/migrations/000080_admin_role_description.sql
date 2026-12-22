-- The admin role is given globally and in single projects, so its
-- description says what it gives in each. A description an admin wrote
-- stays.
UPDATE roles
   SET description = 'Everything in its scope: in a project its hosts, members and settings; as global role also users, roles and the server.'
 WHERE slug = 'admin'
   AND description = 'Full access including user / role management and server settings.';
