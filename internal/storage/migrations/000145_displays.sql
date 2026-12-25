-- Links with which a display on a wall shows a project (#676,
-- docs/design/wall-display.md). secret_hash is the SHA-256 in hex; the secret
-- is stored nowhere. names: the display names the hosts. addresses is a JSON
-- list of where it may be used from, empty for anywhere. What made_by may do is
-- checked again with every request. Times are Unix milliseconds, 0 for never.
CREATE TABLE displays (
    id             TEXT PRIMARY KEY,
    project_id     TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    secret_hash    TEXT NOT NULL,
    name           TEXT NOT NULL,
    names          BIGINT NOT NULL DEFAULT 0,
    addresses      TEXT NOT NULL DEFAULT '[]',
    made_by        TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at     BIGINT NOT NULL,
    last_used_at   BIGINT NOT NULL DEFAULT 0,
    last_used_from TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_displays_project ON displays(project_id);
CREATE INDEX idx_displays_made_by ON displays(made_by);
