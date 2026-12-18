-- PostgreSQL body of 000046_install_download_max_uses.sql (BIGINT /
-- TIMESTAMPTZ).
ALTER TABLE install_download_tokens ADD COLUMN max_uses BIGINT NOT NULL DEFAULT 1
    CHECK (max_uses >= 1);
ALTER TABLE install_download_tokens ADD COLUMN uses BIGINT NOT NULL DEFAULT 0
    CHECK (uses >= 0);

UPDATE install_download_tokens SET uses = 1 WHERE consumed_at IS NOT NULL;

CREATE TABLE install_download_pats (
    pat_token_id TEXT PRIMARY KEY REFERENCES enrollment_tokens(token_id),
    download_id  TEXT NOT NULL REFERENCES install_download_tokens(download_id) ON DELETE CASCADE,
    used_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_install_download_pats_download
    ON install_download_pats(download_id, used_at);

INSERT INTO install_download_pats (pat_token_id, download_id, used_at)
SELECT consumed_pat_id, download_id, consumed_at
  FROM install_download_tokens
 WHERE consumed_pat_id IS NOT NULL AND consumed_at IS NOT NULL;

ALTER TABLE enrollment_presets ADD COLUMN max_uses BIGINT;
