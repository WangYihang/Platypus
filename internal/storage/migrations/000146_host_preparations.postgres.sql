-- PostgreSQL body of host_preparations. See the shared file for what it does.

CREATE TABLE host_preparations (
    id         TEXT PRIMARY KEY,
    host_id    TEXT   NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id TEXT   NOT NULL,
    kind       TEXT   NOT NULL CHECK (kind IN ('first', 'upgrade')),
    writer     TEXT   NOT NULL,
    started_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    ended_at   BIGINT NOT NULL,
    total      BIGINT NOT NULL,
    done       BIGINT NOT NULL,
    failed     BIGINT NOT NULL,
    seq        BIGINT NOT NULL,
    body       TEXT   NOT NULL
);

CREATE INDEX idx_host_preparations_host ON host_preparations (host_id, started_at);
CREATE INDEX idx_host_preparations_project ON host_preparations (project_id, updated_at);

CREATE TRIGGER host_list_rev_preparation_insert AFTER INSERT ON host_preparations
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_preparation_update AFTER UPDATE ON host_preparations
    FOR EACH ROW WHEN (OLD.done <> NEW.done OR OLD.failed <> NEW.failed OR OLD.total <> NEW.total OR OLD.ended_at <> NEW.ended_at)
    EXECUTE FUNCTION host_list_rev_bump();
