-- Bulk tasks (#533): one row per bulk operation (a command on many
-- hosts) and one per host in it, so the work and its results survive a
-- closed page, a server restart and the loss of a replica.
--
-- A host leaves 'queued' through one claim, committed before anything
-- is sent to its agent, and never goes back: nothing runs twice.
--   queued -> running -> succeeded | failed | offline | cancelled | unknown
--   queued -> cancelled | failed
--   unknown -> a final state, when the runner that claimed it reports late
-- state has no CHECK, so a later state needs no table rebuild.
--
-- title, request and secrets are sealed with the key-encryption key
-- (storage.sealText). secrets holds what is never shown again (the
-- values of environment variables); it is emptied when the task ends.
-- result is the host's answer as it came, output included.
-- build_key is for the plugin kinds, idx_bulk_task_hosts_active for the
-- "already being upgraded" check, which move here next.
-- Times are Unix milliseconds. BIGINT and TEXT are portable, so
-- PostgreSQL needs no body of its own.

CREATE TABLE bulk_tasks (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL,
    title           TEXT NOT NULL,
    request         TEXT NOT NULL,
    secrets         TEXT NOT NULL DEFAULT '',
    build_key       TEXT NOT NULL DEFAULT '',
    selector        TEXT NOT NULL DEFAULT '',
    max_concurrency BIGINT NOT NULL,
    retry_of        TEXT NOT NULL DEFAULT '',
    created_by      TEXT NOT NULL,
    token_id        TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    cancelled_at    BIGINT,
    cancelled_by    TEXT NOT NULL DEFAULT '',
    finished_at     BIGINT
);

CREATE INDEX idx_bulk_tasks_list ON bulk_tasks(project_id, created_at, id);
CREATE INDEX idx_bulk_tasks_open ON bulk_tasks(created_at) WHERE finished_at IS NULL;

CREATE TABLE bulk_task_hosts (
    task_id     TEXT NOT NULL REFERENCES bulk_tasks(id) ON DELETE CASCADE,
    seq         BIGINT NOT NULL,
    host_id     TEXT NOT NULL,
    agent_id    TEXT NOT NULL,
    hostname    TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL,
    code        TEXT NOT NULL DEFAULT '',
    error       TEXT NOT NULL DEFAULT '',
    result      TEXT NOT NULL DEFAULT '',
    runner      TEXT NOT NULL DEFAULT '',
    deadline_at BIGINT,
    started_at  BIGINT,
    finished_at BIGINT,
    PRIMARY KEY (task_id, seq),
    UNIQUE (task_id, agent_id)
);

CREATE INDEX idx_bulk_task_hosts_state ON bulk_task_hosts(task_id, state);
CREATE INDEX idx_bulk_task_hosts_active ON bulk_task_hosts(state, agent_id)
    WHERE state IN ('queued', 'running');
