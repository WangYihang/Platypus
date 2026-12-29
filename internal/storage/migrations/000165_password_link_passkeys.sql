-- remove_passkeys: whoever made the link for a new password chose that the
-- passkeys of the user go with the old one (#699, docs/passkeys.md).
ALTER TABLE account_links ADD COLUMN remove_passkeys BIGINT NOT NULL DEFAULT 0;
