-- Problems (#583, #584, #585, docs/design/ops-plugins.md): what is broken on a
-- host, one row for each thing and what is wrong with it.
--
-- host_problems is what the last collection of a kind found; each replaces
-- the rows of its host and kind and keeps first_seen_unix. item names the thing
-- for ever, such as a service, name is what people read. expected_problems is what
-- somebody marked as expected, on one host or, without host_id, on all of the
-- project; it no longer covers a problem that is more severe than severity_rank
-- (0 is critical).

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

-- The services of a host (#583). Their items are in host_audit_items (000088).

ALTER TABLE inventory_policies ADD COLUMN collect_services BIGINT NOT NULL DEFAULT 1;

-- A source of alerts, see 000073_alerts.sql.

CREATE TRIGGER alert_source_services_insert AFTER INSERT ON host_inventory_status
WHEN new.kind = 'services' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_services_update AFTER UPDATE ON host_inventory_status
WHEN new.kind = 'services' BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

-- They are collected every few minutes and are not in the list of hosts, so
-- they do not make it new each time.

DROP TRIGGER host_list_rev_audits_update;
CREATE TRIGGER host_list_rev_audits_update AFTER UPDATE ON host_audits
WHEN new.kind <> 'services' BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
