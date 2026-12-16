-- Security findings scaling (#430): a latest-scan pointer per host and
-- an index that serves the findings list in its sort order.
--
-- 1. host_security_latest_scans holds one row per scanned host naming
--    its most recent scan. The project Security page and the host list
--    join through it instead of running a "latest scan for this host"
--    subquery per row over the retained history. SecurityScansRepo.Save
--    refreshes the row in the transaction that inserts the scan; ties on
--    started_at_unix go to the scan saved last (highest rowid).
--
-- 2. severity_rank is the severity's sort position (critical=0 ... info=4,
--    anything else 5), stored so the list can order and keyset-page on a
--    plain column instead of a CASE expression. Save sets it; existing
--    rows are backfilled here.

CREATE TABLE host_security_latest_scans (
    host_id         TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL,
    scan_id         TEXT NOT NULL,
    started_at_unix INTEGER NOT NULL,
    FOREIGN KEY (host_id) REFERENCES hosts(id) ON DELETE CASCADE,
    FOREIGN KEY (scan_id) REFERENCES host_security_scans(id) ON DELETE CASCADE
);

CREATE INDEX idx_security_latest_project
    ON host_security_latest_scans(project_id, scan_id);

INSERT INTO host_security_latest_scans (host_id, project_id, scan_id, started_at_unix)
SELECT s.host_id, s.project_id, s.id, s.started_at_unix
  FROM host_security_scans s
 WHERE s.rowid = (
       SELECT s2.rowid FROM host_security_scans s2
        WHERE s2.host_id = s.host_id
        ORDER BY s2.started_at_unix DESC, s2.rowid DESC
        LIMIT 1
 );

ALTER TABLE host_security_findings ADD COLUMN severity_rank INTEGER NOT NULL DEFAULT 5;

UPDATE host_security_findings SET severity_rank = CASE severity
    WHEN 'critical' THEN 0
    WHEN 'high'     THEN 1
    WHEN 'medium'   THEN 2
    WHEN 'low'      THEN 3
    WHEN 'info'     THEN 4
    ELSE 5
END;

CREATE INDEX idx_security_findings_scan_rank
    ON host_security_findings(scan_id, severity_rank, id);
