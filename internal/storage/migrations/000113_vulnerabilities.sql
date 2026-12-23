-- Known vulnerabilities (#603, docs/design/known-vulnerabilities.md). All of it
-- can be made again from the files of the distributions and host_package_lists,
-- but for the marks in expected_problems.
--
-- vulnerability_sources is a file that was read, vulnerability_data what is kept
-- of it: the vulnerabilities of a package in a release, as JSON.
--
-- vulnerable_packages is a package in one version on one or more hosts, and
-- package_vulnerabilities what it has: one kernel has 10,000, so they are not
-- stored for each host. Neither ever changes: with other results it gets another
-- id, and one that no host has any more is deleted.
--
-- host_vulnerability_checks says how the comparison of a host went.

CREATE TABLE vulnerability_sources (
    id               TEXT PRIMARY KEY,
    etag             TEXT NOT NULL DEFAULT '',
    file             TEXT NOT NULL DEFAULT '',
    releases         TEXT NOT NULL DEFAULT '',
    checked_at_unix  BIGINT NOT NULL DEFAULT 0,
    imported_at_unix BIGINT NOT NULL DEFAULT 0,
    error            TEXT NOT NULL DEFAULT ''
);

CREATE TABLE vulnerability_data (
    source   TEXT NOT NULL,
    release  TEXT NOT NULL,
    package  TEXT NOT NULL,
    payload  TEXT NOT NULL,
    encoding TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (source, release, package)
);

CREATE TABLE vulnerable_packages (
    id        TEXT PRIMARY KEY,
    package   TEXT NOT NULL,
    installed TEXT NOT NULL
);

CREATE TABLE package_vulnerabilities (
    package_id    TEXT NOT NULL REFERENCES vulnerable_packages(id) ON DELETE CASCADE,
    vulnerability TEXT NOT NULL,
    package       TEXT NOT NULL,
    severity      TEXT NOT NULL,
    severity_rank BIGINT NOT NULL,
    fixed         TEXT NOT NULL DEFAULT '',
    pro           TEXT NOT NULL DEFAULT '',
    since_unix    BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (package_id, vulnerability)
);

CREATE INDEX idx_package_vulnerabilities_vulnerability ON package_vulnerabilities(vulnerability, package);

CREATE TABLE host_vulnerable_packages (
    host_id    TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    package_id TEXT NOT NULL REFERENCES vulnerable_packages(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL,
    PRIMARY KEY (host_id, package_id)
);

CREATE INDEX idx_host_vulnerable_packages_package ON host_vulnerable_packages(package_id, host_id);
CREATE INDEX idx_host_vulnerable_packages_project ON host_vulnerable_packages(project_id, package_id);

CREATE TABLE host_vulnerability_checks (
    host_id        TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id     TEXT NOT NULL,
    state          TEXT NOT NULL,
    packages       BIGINT NOT NULL DEFAULT 0,
    unknown        BIGINT NOT NULL DEFAULT 0,
    basis          TEXT NOT NULL DEFAULT '',
    judged_at_unix BIGINT NOT NULL
);

CREATE INDEX idx_host_vulnerability_checks_project ON host_vulnerability_checks(project_id, state);

ALTER TABLE inventory_policies ADD COLUMN collect_vulnerabilities BIGINT NOT NULL DEFAULT 1;

-- A source of alerts, see 000073_alerts.sql.

CREATE TRIGGER alert_source_vulnerabilities_insert AFTER INSERT ON host_vulnerability_checks BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, 'vulnerabilities', new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;

CREATE TRIGGER alert_source_vulnerabilities_update AFTER UPDATE ON host_vulnerability_checks BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev) VALUES (new.host_id, 'vulnerabilities', new.project_id, 1)
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
