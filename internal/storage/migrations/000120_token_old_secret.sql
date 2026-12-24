-- A new secret for a personal access token (#626,
-- docs/design/access-policies.md). The hash of the one before, in hex and
-- without a mark, works until a time (milliseconds). It stays afterwards: then
-- the token has had another secret. A server that does not know the columns
-- refuses the old secret at once.
-- A tunnel names the secret it was opened with (optoken.SecretID).

ALTER TABLE auth_tokens ADD COLUMN old_secret_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_tokens ADD COLUMN old_secret_until BIGINT NOT NULL DEFAULT 0;
ALTER TABLE auth_tokens ADD COLUMN old_secret_used_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE tunnels ADD COLUMN secret_id TEXT NOT NULL DEFAULT '';
