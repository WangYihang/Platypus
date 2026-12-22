-- PostgreSQL body of 000073_autostart.sql (BIGINT columns, trigger
-- function of the baseline); the tables are described there.

ALTER TABLE inventory_policies ADD COLUMN collect_autostart BIGINT NOT NULL DEFAULT 1;

CREATE TABLE host_autostart (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix BIGINT NOT NULL,
    updated_at_unix   BIGINT NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_autostart_project ON host_autostart(project_id);

CREATE TABLE host_autostart_entries (
    host_id    TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    seq        BIGINT NOT NULL,
    kind       TEXT NOT NULL,
    scope      TEXT NOT NULL,
    username   TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL,
    path       TEXT NOT NULL,
    line       BIGINT NOT NULL DEFAULT 0,
    starts_on  TEXT NOT NULL,
    schedule   TEXT NOT NULL DEFAULT '',
    enabled    BIGINT NOT NULL DEFAULT 1,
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
    severity_rank   BIGINT NOT NULL,
    confidence      TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL,
    evidence        TEXT NOT NULL,
    remediation     TEXT NOT NULL,
    scanned_at_unix BIGINT NOT NULL,
    kind            TEXT NOT NULL
);

CREATE INDEX idx_host_inventory_findings_project
    ON host_inventory_findings(project_id, host_id);
CREATE INDEX idx_host_inventory_findings_host
    ON host_inventory_findings(host_id, kind, severity_rank, id);

CREATE TRIGGER host_list_rev_autostart_insert AFTER INSERT ON host_autostart
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_autostart_update AFTER UPDATE ON host_autostart
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_autostart_delete AFTER DELETE ON host_autostart
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
