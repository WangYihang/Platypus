-- Reusable install links: a download token can now be fetched up to
-- max_uses times (default 1 preserves the historical one-shot
-- behaviour). Each successful fetch still mints a fresh single-use PAT.
ALTER TABLE install_download_tokens ADD COLUMN max_uses INTEGER NOT NULL DEFAULT 1
    CHECK (max_uses >= 1);
ALTER TABLE install_download_tokens ADD COLUMN uses INTEGER NOT NULL DEFAULT 0
    CHECK (uses >= 0);

-- Existing consumed rows were single-use links; backfill their counter
-- so they keep reporting as consumed after the status calculation moves
-- from consumed_at to uses >= max_uses.
UPDATE install_download_tokens SET uses = 1 WHERE consumed_at IS NOT NULL;

-- One install link can mint many PATs (one per fetch). Keep every
-- PAT -> link mapping so enrollment can recover the link's plugin
-- baseline for every host, not only the most recent one.
CREATE TABLE install_download_pats (
    pat_token_id TEXT PRIMARY KEY REFERENCES enrollment_tokens(token_id),
    download_id  TEXT NOT NULL REFERENCES install_download_tokens(download_id) ON DELETE CASCADE,
    used_at      DATETIME NOT NULL
);
CREATE INDEX idx_install_download_pats_download
    ON install_download_pats(download_id, used_at);

INSERT INTO install_download_pats (pat_token_id, download_id, used_at)
SELECT consumed_pat_id, download_id, consumed_at
  FROM install_download_tokens
 WHERE consumed_pat_id IS NOT NULL AND consumed_at IS NOT NULL;

-- Saved enrollment presets can remember the install link's max uses
-- alongside its TTL. NULL means "use the server default (1)".
ALTER TABLE enrollment_presets ADD COLUMN max_uses INTEGER;
