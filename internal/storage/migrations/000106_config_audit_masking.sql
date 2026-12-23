-- Stored results of the configuration audit that may show a password from a
-- command line. The server masks it in each and takes the row off this list
-- when it starts (ConfigAuditsRepo.MaskStored): SQL cannot find it. The list
-- is empty after that; results that come in are masked before they are stored.
CREATE TABLE config_audit_unmasked (
    source TEXT NOT NULL, -- 'leak': host_config_leaks, 'job': resumable_jobs
    id     TEXT NOT NULL,
    PRIMARY KEY (source, id)
);

INSERT INTO config_audit_unmasked (source, id)
SELECT 'leak', id FROM host_config_leaks WHERE auditor_id IN ('shell.history', 'env.process')
UNION ALL
SELECT 'job', id FROM resumable_jobs
 WHERE plugin_id = 'com.platypus.sys-config-audit' AND method = 'config_audit' AND result IS NOT NULL;
