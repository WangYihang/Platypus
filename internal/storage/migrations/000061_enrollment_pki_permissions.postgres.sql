-- PostgreSQL body of 000061_enrollment_pki_permissions.sql (BIGINT for
-- the flag column, as the baseline's other 0/1 columns).
--
-- Enrollment and PKI permissions, and where token scopes bind (#441).
--
-- A project's enrollment tokens, install links and enrollment presets,
-- and its CA, issued certificates and CRL, were managed by the project
-- admin role as a whole (a role had to hold every permission of the
-- builtin admin role). The operation layer checks one permission per
-- action, so they get their own:
--
--   hosts:enroll  issue, list and revoke enrollment tokens and install
--                 links; manage enrollment presets
--   projects:pki  read and initialise the project CA, list and revoke
--                 issued certificates, publish the CRL
--
-- Both go to every role that holds every permission of the builtin
-- admin role (leaving out the two added here): exactly the set the old
-- gate let through, so nobody gains or loses access.
--
-- Personal access tokens: scopes used to bind over MCP only; REST gave a
-- token its owner's access. scopes_enforced = 1 marks a token whose
-- scopes bind on every surface (issued from now on); the tokens already
-- issued, and any an older replica issues during a rolling upgrade, keep
-- 0 and with it the behaviour they were issued under.

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('hosts:enroll', 'hosts',    'Issue and revoke enrollment tokens and install links; manage enrollment presets.', CURRENT_TIMESTAMP),
    ('projects:pki', 'projects', 'Manage the project CA, its issued certificates and its CRL.',                      CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, p.slug FROM roles r, permissions p
    WHERE p.slug IN ('hosts:enroll', 'projects:pki')
      AND NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin'
          AND ap.perm_slug NOT IN ('hosts:enroll', 'projects:pki')
          AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;

ALTER TABLE auth_tokens ADD COLUMN scopes_enforced BIGINT NOT NULL DEFAULT 0 CHECK (scopes_enforced IN (0, 1));
