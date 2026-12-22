-- Autostart inventory (#443): what the sys-autostart collector found that
-- starts by itself on a host, and what sudo allows.
--
-- host_autostart keeps the head of the latest collection per host: what
-- it covers and what could not be read. It has the columns of
-- host_env_snapshots (snapshotStore).
--
-- host_autostart_entries holds the entries of that collection, one row
-- each. commands has a line "directive<tab>command" per command, flags is
-- ",a,b," or empty, and details the rest as JSON. Each collection
-- replaces a host's rows.
--
-- host_inventory_findings holds what the rules concluded, for every
-- inventory kind but the SSH audit (000070); kind is the inventory kind.
-- The Security findings list them while the policy collects the kind; id
-- is "<host id>:<check id>".

ALTER TABLE inventory_policies ADD COLUMN collect_autostart INTEGER NOT NULL DEFAULT 1;

CREATE TABLE host_autostart (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_autostart_project ON host_autostart(project_id);

CREATE TABLE host_autostart_entries (
    host_id    TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    seq        INTEGER NOT NULL,
    kind       TEXT NOT NULL,
    scope      TEXT NOT NULL,
    username   TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL,
    path       TEXT NOT NULL,
    line       INTEGER NOT NULL DEFAULT 0,
    starts_on  TEXT NOT NULL,
    schedule   TEXT NOT NULL DEFAULT '',
    enabled    INTEGER NOT NULL DEFAULT 1,
    commands   TEXT NOT NULL DEFAULT '',
    flags      TEXT NOT NULL DEFAULT '',
    details    TEXT NOT NULL,
    PRIMARY KEY (host_id, seq)
);

CREATE TABLE host_inventory_findings (
    id              TEXT PRIMARY KEY,
    host_id         TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id      TEXT NOT NULL,
    check_id        TEXT NOT NULL,
    category        TEXT NOT NULL,
    severity        TEXT NOT NULL,
    severity_rank   INTEGER NOT NULL,
    confidence      TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL,
    evidence        TEXT NOT NULL,
    remediation     TEXT NOT NULL,
    scanned_at_unix INTEGER NOT NULL,
    kind            TEXT NOT NULL
);

CREATE INDEX idx_host_inventory_findings_project
    ON host_inventory_findings(project_id, host_id);
CREATE INDEX idx_host_inventory_findings_host
    ON host_inventory_findings(host_id, kind, severity_rank, id);

CREATE TRIGGER host_list_rev_autostart_insert AFTER INSERT ON host_autostart BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_autostart_update AFTER UPDATE ON host_autostart BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_autostart_delete AFTER DELETE ON host_autostart BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
