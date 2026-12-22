-- Inspections: named sets of checks over data that is stored already
-- (#470, docs/design/inspections.md).
--
-- inspections: checks is a JSON list of the checks and their parameters,
-- scope the hosts as in alert_rules.
--
-- inspection_runs: name, checks and scope are the inspection's as they were
-- when the run began. previous_id is the run it is compared with. finished_at
-- is NULL while it runs, and counts then a JSON object of numbers by check.
--
-- inspection_hosts: a host the run has looked at. It has no foreign key to
-- hosts, so a run keeps what it found when a host is deleted. collected is a
-- JSON object of when each kind of data was collected.
--
-- inspection_results: only what is not 'passed'. A check of the run without
-- a row passed on every host of the run. findings is a JSON list of the first
-- ones, findings_total counts all.
--
-- Times are Unix milliseconds, in collected Unix seconds.

CREATE TABLE inspections (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    checks     TEXT NOT NULL,
    scope      TEXT NOT NULL DEFAULT '{}',
    created_by TEXT NOT NULL DEFAULT '',
    created_at BIGINT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at BIGINT NOT NULL
);

CREATE INDEX idx_inspections_project ON inspections(project_id, created_at, id);

CREATE TABLE inspection_runs (
    id            TEXT PRIMARY KEY,
    inspection_id TEXT NOT NULL REFERENCES inspections(id) ON DELETE CASCADE,
    project_id    TEXT NOT NULL,
    name          TEXT NOT NULL,
    checks        TEXT NOT NULL,
    scope         TEXT NOT NULL,
    previous_id   TEXT NOT NULL DEFAULT '',
    started_by    TEXT NOT NULL DEFAULT '',
    started_at    BIGINT NOT NULL,
    finished_at   BIGINT,
    error         TEXT NOT NULL DEFAULT '',
    hosts         BIGINT NOT NULL DEFAULT 0,
    hosts_failed  BIGINT NOT NULL DEFAULT 0,
    counts        TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX idx_inspection_runs_list ON inspection_runs(inspection_id, started_at, id);
CREATE UNIQUE INDEX idx_inspection_runs_one ON inspection_runs(inspection_id) WHERE finished_at IS NULL;
CREATE INDEX idx_inspection_runs_finished ON inspection_runs(finished_at);

CREATE TABLE inspection_hosts (
    run_id    TEXT NOT NULL REFERENCES inspection_runs(id) ON DELETE CASCADE,
    host_id   TEXT NOT NULL,
    hostname  TEXT NOT NULL,
    collected TEXT NOT NULL DEFAULT '{}',
    PRIMARY KEY (run_id, host_id)
);

CREATE INDEX idx_inspection_hosts_name ON inspection_hosts(run_id, hostname, host_id);

CREATE TABLE inspection_results (
    run_id         TEXT NOT NULL REFERENCES inspection_runs(id) ON DELETE CASCADE,
    host_id        TEXT NOT NULL,
    check_id       TEXT NOT NULL,
    result         TEXT NOT NULL,
    reason         TEXT NOT NULL DEFAULT '',
    findings       TEXT NOT NULL DEFAULT '',
    findings_total BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (run_id, host_id, check_id)
);
