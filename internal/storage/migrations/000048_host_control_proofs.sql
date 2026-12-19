-- Home control proof state per host.
--
-- The server issues one stable random token per host and the
-- sys-home-proof plugin writes it to ~/.platypus/proof.json on every
-- agent connect (and on manual rotation). One row per host; rotating
-- replaces the token in place. issued_at / written_at are RFC3339
-- timestamps as written into the proof file; last_error records the
-- most recent failed write so the UI can surface it and the next
-- connect can retry.

CREATE TABLE host_control_proofs (
    host_id          TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id       TEXT NOT NULL,
    token            TEXT NOT NULL,
    path             TEXT NOT NULL DEFAULT '',
    issued_at        TEXT NOT NULL,
    written_at       TEXT NOT NULL DEFAULT '',
    last_error       TEXT NOT NULL DEFAULT '',
    created_at_unix  INTEGER NOT NULL,
    updated_at_unix  INTEGER NOT NULL
);

CREATE INDEX idx_host_control_proofs_project
    ON host_control_proofs(project_id);
