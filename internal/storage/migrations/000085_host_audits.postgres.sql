-- PostgreSQL body of 000085_host_audits.sql (BIGINT columns, trigger
-- function of the baseline); the tables are described there.

ALTER TABLE inventory_policies ADD COLUMN collect_credential_files BIGINT NOT NULL DEFAULT 1;
ALTER TABLE inventory_policies ADD COLUMN collect_network_security BIGINT NOT NULL DEFAULT 1;

CREATE TABLE host_audits (
    host_id           TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    kind              TEXT NOT NULL,
    project_id        TEXT NOT NULL,
    collected_at_unix BIGINT NOT NULL,
    updated_at_unix   BIGINT NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (host_id, kind)
);

CREATE INDEX idx_host_audits_project ON host_audits(project_id);

CREATE TABLE host_audit_items (
    host_id  TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    kind     TEXT NOT NULL,
    seq      BIGINT NOT NULL,
    type     TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    name     TEXT NOT NULL,
    flags    TEXT NOT NULL DEFAULT '',
    details  TEXT NOT NULL,
    PRIMARY KEY (host_id, kind, seq)
);

CREATE TRIGGER host_list_rev_audits_insert AFTER INSERT ON host_audits
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_audits_update AFTER UPDATE ON host_audits
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_audits_delete AFTER DELETE ON host_audits
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();

CREATE TRIGGER alert_source_audits_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind IN ('credential_files', 'network_security')) EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_audits_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind IN ('credential_files', 'network_security')) EXECUTE FUNCTION alert_source_bump();
