-- Where a personal access token may be used from (#625,
-- docs/design/access-policies.md): addresses and ranges with a space between
-- them, or empty for anywhere, as all were before. The secret_hash of a token
-- with addresses has a mark (optoken.Mark), so that a server which does not
-- know the column refuses the token.

ALTER TABLE auth_tokens ADD COLUMN addresses TEXT NOT NULL DEFAULT '';
