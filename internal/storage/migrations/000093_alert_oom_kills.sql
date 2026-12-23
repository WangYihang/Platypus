-- Alerts on processes that were ended for lack of memory (#450): the kills
-- of a host are a source of alert_sources, see 000073_alerts.sql.

CREATE TRIGGER alert_source_oom_kills_insert AFTER INSERT ON host_oom_kills BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev)
    SELECT id, 'oom_kills', project_id, 1 FROM hosts WHERE id = new.host_id
    ON CONFLICT(host_id, source) DO UPDATE SET rev = rev + 1, project_id = excluded.project_id;
END;
