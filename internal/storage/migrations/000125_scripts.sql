-- Saved scripts with at most one schedule each (#615). A run is a bulk task.
-- body is sealed with the key-encryption key (storage.sealText). revision goes
-- up with every save, so that an outdated copy overwrites nothing. A schedule
-- runs with the right of updated_by, and with their token when token_id is
-- set. skipped says why the run due at skipped_at was left out.
-- Times are Unix milliseconds, 0 for none.
CREATE TABLE scripts (
    id          TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    body        TEXT NOT NULL,
    interpreter TEXT NOT NULL,
    timeout_sec BIGINT NOT NULL,
    scope       TEXT NOT NULL DEFAULT '{}',
    schedule    TEXT NOT NULL DEFAULT '',
    next_run_at BIGINT NOT NULL DEFAULT 0,
    stopped_at  BIGINT NOT NULL DEFAULT 0,
    skipped     TEXT NOT NULL DEFAULT '',
    skipped_at  BIGINT NOT NULL DEFAULT 0,
    revision    BIGINT NOT NULL DEFAULT 1,
    created_by  TEXT NOT NULL,
    created_at  BIGINT NOT NULL,
    updated_by  TEXT NOT NULL,
    token_id    TEXT NOT NULL DEFAULT '',
    updated_at  BIGINT NOT NULL
);

CREATE INDEX idx_scripts_project ON scripts(project_id, created_at, id);
CREATE INDEX idx_scripts_due ON scripts(next_run_at) WHERE next_run_at > 0;

-- script_id is the script a task ran, scheduled whether its schedule began it.
-- stop_after: with that many hosts failed or unknown the queued ones are
-- cancelled; 0 never.
ALTER TABLE bulk_tasks ADD COLUMN script_id TEXT NOT NULL DEFAULT '';
ALTER TABLE bulk_tasks ADD COLUMN scheduled BIGINT NOT NULL DEFAULT 0;
ALTER TABLE bulk_tasks ADD COLUMN stop_after BIGINT NOT NULL DEFAULT 0;
CREATE INDEX idx_bulk_tasks_script ON bulk_tasks(script_id, created_at, id) WHERE script_id <> '';
