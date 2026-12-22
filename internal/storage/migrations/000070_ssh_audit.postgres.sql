-- PostgreSQL body of 000070_ssh_audit.sql (BIGINT columns, trigger
-- function of the baseline); the tables are described there.

ALTER TABLE inventory_policies ADD COLUMN collect_ssh_audit BIGINT NOT NULL DEFAULT 1;

CREATE TABLE host_ssh_audits (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix BIGINT NOT NULL,
    updated_at_unix   BIGINT NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_ssh_audits_project ON host_ssh_audits(project_id);

CREATE TABLE host_ssh_keys (
    host_id     TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    seq         BIGINT NOT NULL,
    project_id  TEXT NOT NULL,
    kind        TEXT NOT NULL,
    username    TEXT NOT NULL DEFAULT '',
    path        TEXT NOT NULL,
    line        BIGINT NOT NULL DEFAULT 0,
    key_type    TEXT NOT NULL,
    bits        BIGINT NOT NULL DEFAULT 0,
    fingerprint TEXT NOT NULL,
    comment     TEXT NOT NULL DEFAULT '',
    options     TEXT NOT NULL DEFAULT '',
    truncated   BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (host_id, seq)
);

CREATE INDEX idx_host_ssh_keys_fingerprint
    ON host_ssh_keys(project_id, fingerprint, host_id, seq);

CREATE TABLE host_ssh_findings (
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
    scanned_at_unix BIGINT NOT NULL
);

CREATE INDEX idx_host_ssh_findings_host
    ON host_ssh_findings(host_id, severity_rank, id);

CREATE TRIGGER host_list_rev_ssh_audit_insert AFTER INSERT ON host_ssh_audits
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_ssh_audit_update AFTER UPDATE ON host_ssh_audits
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_ssh_audit_delete AFTER DELETE ON host_ssh_audits
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_inventory_policy_insert AFTER INSERT ON inventory_policies
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_inventory_policy_update AFTER UPDATE ON inventory_policies
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_inventory_policy_delete AFTER DELETE ON inventory_policies
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
