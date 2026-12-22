-- Login timeline (#445): what the sys-logins collector read from a
-- host's login records and logs.
--
-- host_auth_events has one row per record, kept until a retention
-- setting deletes it. event_key is the collector's hash of the record,
-- so reading it again changes nothing; it is never shown, because the
-- name in a failed login can be a password and could be guessed from it.
--
-- Two logs can hold one login (wtmp and the journal). The later row to
-- arrive then names the first in dup_of and lists leave it out. That is
-- decided once, when the row is written, so a page never changes behind
-- a reader (AuthEventRepo.Insert has the rule).
--
-- name_private: username was typed by someone who did not get in and is
-- no account, so it may be a password. times is how often the event
-- happened, for a log that counts repeats. details is JSON.
--
-- host_auth_sources says per log how far it was read: the newest event
-- seen, when it was read last, and in payload since when it is complete
-- and which stretches are still missing.

ALTER TABLE inventory_policies ADD COLUMN collect_auth_events INTEGER NOT NULL DEFAULT 1;

CREATE TABLE host_auth_events (
    id                TEXT PRIMARY KEY,
    host_id           TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    event_key         TEXT NOT NULL,
    source            TEXT NOT NULL,
    kind              TEXT NOT NULL,
    ts_us             INTEGER NOT NULL,
    username          TEXT NOT NULL DEFAULT '',
    name_private      INTEGER NOT NULL DEFAULT 0,
    success           INTEGER,
    remote_ip         TEXT NOT NULL DEFAULT '',
    remote_host       TEXT NOT NULL DEFAULT '',
    tty               TEXT NOT NULL DEFAULT '',
    pid               INTEGER NOT NULL DEFAULT 0,
    key_fingerprint   TEXT NOT NULL DEFAULT '',
    times             INTEGER NOT NULL DEFAULT 1,
    dup_of            TEXT NOT NULL DEFAULT '',
    collected_at_unix INTEGER NOT NULL,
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
    watermark_us       INTEGER NOT NULL DEFAULT 0,
    read_at_unix       INTEGER NOT NULL DEFAULT 0,
    pruned_before_unix INTEGER NOT NULL DEFAULT 0,
    payload            TEXT NOT NULL,
    PRIMARY KEY (host_id, source)
);
