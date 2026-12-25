-- Rounds in which the server installed plugins on a host (#677): all of them
-- on a new host, or what changed after an upgrade of the server. The last
-- rounds of a host are kept, for its page and its log.
--
-- body has the plugins, one record per attempt. writer is the link that
-- writes the row; the next link takes it over. Times are in milliseconds.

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

-- The list of hosts shows them.
CREATE TRIGGER host_list_rev_preparation_insert AFTER INSERT ON host_preparations BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_preparation_update AFTER UPDATE ON host_preparations
WHEN old.done <> new.done OR old.failed <> new.failed OR old.total <> new.total OR old.ended_at <> new.ended_at BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
