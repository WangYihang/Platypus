-- PostgreSQL body of alert_oom_kills (trigger function). See the shared file
-- for what it does.

CREATE FUNCTION alert_source_oom_kills() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO alert_sources (host_id, source, project_id, rev)
    SELECT id, 'oom_kills', project_id, 1 FROM hosts WHERE id = NEW.host_id
    ON CONFLICT (host_id, source) DO UPDATE SET rev = alert_sources.rev + 1, project_id = excluded.project_id;
    RETURN NULL;
END $$;

CREATE TRIGGER alert_source_oom_kills_insert AFTER INSERT ON host_oom_kills
    FOR EACH ROW EXECUTE FUNCTION alert_source_oom_kills();
