-- PostgreSQL body of 000108_problems.sql: its triggers call the functions of
-- the baseline, the rest is the same.

CREATE TABLE host_problems (
    id              TEXT PRIMARY KEY,
    host_id         TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id      TEXT NOT NULL,
    kind            TEXT NOT NULL,
    item            TEXT NOT NULL,
    problem         TEXT NOT NULL,
    severity        TEXT NOT NULL,
    severity_rank   BIGINT NOT NULL,
    name            TEXT NOT NULL,
    title           TEXT NOT NULL,
    detail          TEXT NOT NULL DEFAULT '',
    first_seen_unix BIGINT NOT NULL,
    seen_at_unix    BIGINT NOT NULL
);

CREATE INDEX idx_host_problems_project ON host_problems(project_id, severity_rank, id);
CREATE INDEX idx_host_problems_host ON host_problems(host_id, kind);

CREATE TABLE expected_problems (
    project_id     TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    host_id        TEXT NOT NULL DEFAULT '',
    kind           TEXT NOT NULL,
    item           TEXT NOT NULL,
    problem        TEXT NOT NULL,
    severity_rank  BIGINT NOT NULL,
    note           TEXT NOT NULL DEFAULT '',
    marked_by      TEXT NOT NULL DEFAULT '',
    marked_at_unix BIGINT NOT NULL,
    PRIMARY KEY (project_id, kind, item, problem, host_id)
);

-- The rule about health is on from now on, unless somebody has changed it.
-- What is there already joins the baseline and opens no alert.
UPDATE alert_rules SET enabled = 1 WHERE builtin = 'host_health' AND enabled = 0 AND updated_by = '';

UPDATE permissions SET description = 'Accept changes of watched files and mark problems as expected.' WHERE slug = 'inventory:accept';

ALTER TABLE inventory_policies ADD COLUMN collect_services BIGINT NOT NULL DEFAULT 1;

CREATE TRIGGER alert_source_services_insert AFTER INSERT ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'services') EXECUTE FUNCTION alert_source_bump();
CREATE TRIGGER alert_source_services_update AFTER UPDATE ON host_inventory_status
    FOR EACH ROW WHEN (NEW.kind = 'services') EXECUTE FUNCTION alert_source_bump();

DROP TRIGGER host_list_rev_audits_update ON host_audits;
CREATE TRIGGER host_list_rev_audits_update AFTER UPDATE ON host_audits
    FOR EACH ROW WHEN (NEW.kind <> 'services') EXECUTE FUNCTION host_list_rev_bump();
