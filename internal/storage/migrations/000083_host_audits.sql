-- Audits of a host that share their tables: credential files (#478) and
-- network security (#477), and later kinds.
--
-- host_audits keeps the head of the latest collection per host and kind. It
-- has the columns of host_env_snapshots (snapshotStore) and kind.
--
-- host_audit_items holds the items of that collection, one row each: type,
-- username, name and flags (",a,b," or empty) are what a list filters by,
-- details is the whole item as JSON. Each collection replaces the rows. The
-- findings are in host_inventory_findings (000074).

ALTER TABLE inventory_policies ADD COLUMN collect_credential_files INTEGER NOT NULL DEFAULT 1;
ALTER TABLE inventory_policies ADD COLUMN collect_network_security INTEGER NOT NULL DEFAULT 1;

CREATE TABLE host_audits (
    host_id           TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    kind              TEXT NOT NULL,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (host_id, kind)
);

CREATE INDEX idx_host_audits_project ON host_audits(project_id);

CREATE TABLE host_audit_items (
    host_id  TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    kind     TEXT NOT NULL,
    seq      INTEGER NOT NULL,
    type     TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    name     TEXT NOT NULL,
    flags    TEXT NOT NULL DEFAULT '',
    details  TEXT NOT NULL,
    PRIMARY KEY (host_id, kind, seq)
);

CREATE TRIGGER host_list_rev_audits_insert AFTER INSERT ON host_audits BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_audits_update AFTER UPDATE ON host_audits BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_audits_delete AFTER DELETE ON host_audits BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

-- Their findings are sources of alerts, as in 000082_alert_finding_kinds.sql.

CREATE TRIGGER alert_source_audits_insert AFTER INSERT ON host_inventory_status
WHEN new.kind IN ('credential_files', 'network_security') BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_audits_update AFTER UPDATE ON host_inventory_status
WHEN new.kind IN ('credential_files', 'network_security') BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
