-- Plugin publisher trust (#475): the server's list of minisign keys
-- that sign plugins.
--
-- plugin_publishers has one row per key id the server has seen, in an
-- install request or reported by an agent as the key of a plugin it
-- has installed (pubkey is '' until an install or an admin supplies
-- the key itself). trusted is the admin's decision (0/1); first_seen_*
-- says when and by whom (user:<id> or agent:<id>) the key was first
-- seen, decided_* the last trust decision. The embedded system key and
-- the keys the marketplace index lists are trusted implicitly and are
-- not stored.
--
-- plugins.allow_unknown_publishers: whether an install signed by a key
-- that is not trusted goes through. Absent, it is false: a fresh
-- deployment refuses unknown publishers. A deployment that already has
-- projects or hosts when this runs keeps allowing them (the setting is
-- seeded true, attributed to its first user), so upgrading does not
-- break installs that worked before; an admin turns it off once the
-- keys in use are trusted.

CREATE TABLE plugin_publishers (
    key_id             TEXT PRIMARY KEY,
    pubkey             TEXT NOT NULL DEFAULT '',
    name               TEXT NOT NULL DEFAULT '',
    trusted            INTEGER NOT NULL DEFAULT 0 CHECK (trusted IN (0, 1)),
    first_seen_at_unix INTEGER NOT NULL DEFAULT 0,
    first_seen_by      TEXT NOT NULL DEFAULT '',
    decided_at_unix    INTEGER NOT NULL DEFAULT 0,
    decided_by         TEXT NOT NULL DEFAULT ''
);

INSERT INTO admin_settings (key, value, updated_at, updated_by)
    SELECT 'plugins.allow_unknown_publishers', 'true', CURRENT_TIMESTAMP, u.id FROM users u
    WHERE EXISTS (SELECT 1 FROM projects) OR EXISTS (SELECT 1 FROM hosts)
    ORDER BY u.created_at, u.id
    LIMIT 1
ON CONFLICT DO NOTHING;
