-- Reading files on hosts starts at the operator role (#570): the built-in
-- viewer role no longer holds files:read. Other roles, and tokens, stay
-- as they are.
DELETE FROM role_permissions WHERE role_slug = 'viewer' AND perm_slug = 'files:read';
