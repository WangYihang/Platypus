-- Alert rules and alerts (#467, docs/design/alerts.md).
--
-- alert_rules: builtin is the kind for the one built-in rule a project
-- has per kind, NULL for a rule someone added. active_from is when the
-- rule was last turned on or changed: what happened before never
-- counts. params and scope are JSON.
--
-- alerts: subject is what the alert is about within its rule (the host,
-- and the key, finding or address). active_key is the subject while the
-- alert is active and NULL afterwards, so the unique index refuses a
-- second active alert. finished_at is set with it: when the condition
-- ended or, for an event, when it was acknowledged. The names of rule
-- and host are copies and there is no foreign key to either: the history
-- outlives both.
--
-- alert_sources: rev counts the writes to a host's data of one source,
-- evaluated_rev is the one the rules have seen. baseline is what was
-- known then (JSON, internal/alerts). The triggers count for every
-- writer, a server of an older release included. The rows seeded here
-- make what is stored now the first baseline.
--
-- alerts:ack goes to every role that holds the builtin operator's whole
-- permission set, alerts:manage to those with the builtin admin's.
-- Reading alerts needs hosts:read and the permission of their source.
--
-- Times are Unix milliseconds.

CREATE TABLE alert_rules (
    id           TEXT PRIMARY KEY,
    project_id   TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL,
    builtin      TEXT,
    name         TEXT NOT NULL,
    enabled      BIGINT NOT NULL,
    active_from  BIGINT NOT NULL,
    severity     TEXT NOT NULL,
    params       TEXT NOT NULL DEFAULT '{}',
    scope        TEXT NOT NULL DEFAULT '{}',
    cooldown_sec BIGINT NOT NULL,
    created_by   TEXT NOT NULL DEFAULT '',
    created_at   BIGINT NOT NULL,
    updated_by   TEXT NOT NULL DEFAULT '',
    updated_at   BIGINT NOT NULL,
    UNIQUE (project_id, builtin)
);

CREATE INDEX idx_alert_rules_list ON alert_rules(project_id, created_at, id);

CREATE TABLE alerts (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    rule_id         TEXT NOT NULL,
    rule_name       TEXT NOT NULL,
    kind            TEXT NOT NULL,
    host_id         TEXT NOT NULL,
    hostname        TEXT NOT NULL DEFAULT '',
    subject         TEXT NOT NULL,
    active_key      TEXT,
    state           TEXT NOT NULL,
    severity        TEXT NOT NULL,
    title           TEXT NOT NULL,
    detail          TEXT NOT NULL DEFAULT '',
    count           BIGINT NOT NULL,
    opened_at       BIGINT NOT NULL,
    last_seen_at    BIGINT NOT NULL,
    acknowledged_at BIGINT,
    acknowledged_by TEXT NOT NULL DEFAULT '',
    finished_at     BIGINT,
    resolved_reason TEXT NOT NULL DEFAULT '',
    UNIQUE (rule_id, active_key)
);

CREATE INDEX idx_alerts_list ON alerts(project_id, last_seen_at, id);
CREATE INDEX idx_alerts_state ON alerts(project_id, state, last_seen_at, id);
CREATE INDEX idx_alerts_host ON alerts(host_id, last_seen_at, id);
CREATE INDEX idx_alerts_subject ON alerts(rule_id, subject, finished_at);
CREATE INDEX idx_alerts_active ON alerts(kind, host_id) WHERE active_key IS NOT NULL;
CREATE INDEX idx_alerts_finished ON alerts(finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE alert_sources (
    host_id       TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    source        TEXT NOT NULL,
    project_id    TEXT NOT NULL,
    rev           BIGINT NOT NULL,
    evaluated_rev BIGINT NOT NULL DEFAULT 0,
    baseline      TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (host_id, source)
);

CREATE INDEX idx_alert_sources_pending ON alert_sources(host_id, source) WHERE rev <> evaluated_rev;

-- The logins a collection brought, whenever they happened.
CREATE INDEX idx_host_auth_events_collected ON host_auth_events(host_id, collected_at_unix);

INSERT INTO alert_sources (host_id, source, project_id, rev)
    SELECT host_id, kind, project_id, 1 FROM host_inventory_status
    WHERE kind IN ('ssh_audit', 'auth_events') AND last_success_unix > 0;
INSERT INTO alert_sources (host_id, source, project_id, rev)
    SELECT host_id, 'security_scan', project_id, 1 FROM host_security_latest_scans;

CREATE TRIGGER alert_source_inventory_insert AFTER INSERT ON host_inventory_status
WHEN new.kind IN ('ssh_audit', 'auth_events') BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_inventory_update AFTER UPDATE ON host_inventory_status
WHEN new.kind IN ('ssh_audit', 'auth_events') BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, new.kind, new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_scan_insert AFTER INSERT ON host_security_latest_scans BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, 'security_scan', new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_scan_update AFTER UPDATE ON host_security_latest_scans BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, 'security_scan', new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('alerts:ack',    'alerts', 'Acknowledge alerts.',              CURRENT_TIMESTAMP),
    ('alerts:manage', 'alerts', 'Change alert rules and webhooks.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'alerts:ack' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions op
        WHERE op.role_slug = 'operator' AND op.perm_slug NOT LIKE 'alerts:%' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = op.perm_slug))
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
    SELECT r.slug, 'alerts:manage' FROM roles r
    WHERE NOT EXISTS (
        SELECT 1 FROM role_permissions ap
        WHERE ap.role_slug = 'admin' AND ap.perm_slug NOT LIKE 'alerts:%' AND NOT EXISTS (
            SELECT 1 FROM role_permissions rp
            WHERE rp.role_slug = r.slug AND rp.perm_slug = ap.perm_slug))
ON CONFLICT DO NOTHING;
