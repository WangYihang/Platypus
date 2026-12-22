-- PostgreSQL body of the login timeline migration (BIGINT columns); the
-- tables are described in the file without .postgres.

ALTER TABLE inventory_policies ADD COLUMN collect_auth_events BIGINT NOT NULL DEFAULT 1;

CREATE TABLE host_auth_events (
    id                TEXT PRIMARY KEY,
    host_id           TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    event_key         TEXT NOT NULL,
    source            TEXT NOT NULL,
    kind              TEXT NOT NULL,
    ts_us             BIGINT NOT NULL,
    username          TEXT NOT NULL DEFAULT '',
    name_private      BIGINT NOT NULL DEFAULT 0,
    success           BIGINT,
    remote_ip         TEXT NOT NULL DEFAULT '',
    remote_host       TEXT NOT NULL DEFAULT '',
    tty               TEXT NOT NULL DEFAULT '',
    pid               BIGINT NOT NULL DEFAULT 0,
    key_fingerprint   TEXT NOT NULL DEFAULT '',
    times             BIGINT NOT NULL DEFAULT 1,
    dup_of            TEXT NOT NULL DEFAULT '',
    collected_at_unix BIGINT NOT NULL,
    details           TEXT NOT NULL DEFAULT '',
    UNIQUE (host_id, event_key)
);

CREATE INDEX idx_host_auth_events_host ON host_auth_events(host_id, ts_us, id);
CREATE INDEX idx_host_auth_events_host_kind ON host_auth_events(host_id, kind, ts_us, id);
CREATE INDEX idx_host_auth_events_project ON host_auth_events(project_id, ts_us, id);
CREATE INDEX idx_host_auth_events_ip ON host_auth_events(project_id, remote_ip, ts_us, id) WHERE remote_ip <> '';
CREATE INDEX idx_host_auth_events_user ON host_auth_events(project_id, username, ts_us, id) WHERE username <> '';
CREATE INDEX idx_host_auth_events_dup ON host_auth_events(dup_of) WHERE dup_of <> '';
CREATE INDEX idx_host_auth_events_key ON host_auth_events(project_id, key_fingerprint, ts_us, id) WHERE key_fingerprint <> '';
CREATE INDEX idx_host_auth_events_host_key ON host_auth_events(host_id, key_fingerprint, ts_us) WHERE key_fingerprint <> '';

-- Where a session ended.
CREATE INDEX idx_host_auth_events_tty ON host_auth_events(host_id, tty, ts_us) WHERE source = 'wtmp';
CREATE INDEX idx_host_auth_events_closed ON host_auth_events(host_id, pid, ts_us) WHERE kind = 'session_closed';

CREATE TABLE host_auth_sources (
    host_id            TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    source             TEXT NOT NULL,
    project_id         TEXT NOT NULL,
    watermark_us       BIGINT NOT NULL DEFAULT 0,
    read_at_unix       BIGINT NOT NULL DEFAULT 0,
    pruned_before_unix BIGINT NOT NULL DEFAULT 0,
    payload            TEXT NOT NULL,
    PRIMARY KEY (host_id, source)
);
