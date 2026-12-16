-- 000042_resumable_waiting.up.sql — a `waiting` state for resumable
-- jobs whose agent is offline, plus indexes for the panel query and
-- finished-job retention (#432, part of the #407 scaling audit).
--
-- Before this, a job whose agent went offline was `paused` with
-- next_run_at = now, so ListActive returned it every tick and the
-- runner re-examined it once a second forever. The new `waiting`
-- state parks such a job with next_run_at pushed to a slow safety
-- re-check horizon; the agent-connect event wakes it by setting
-- next_run_at = now. `waiting` is an active state: the one-active
-- uniqueness and the due-scan index both cover it, and
-- CancelActiveForHost / Runner.CancelForHost (#411) still cancel it
-- when a host is archived.
--
-- SQLite can't ALTER a CHECK constraint, so the table is rebuilt.
-- resumable_jobs has no incoming foreign keys (nothing references it),
-- and its one outgoing FK (project_id -> projects) is satisfied by the
-- copied rows, so the rebuild is safe with foreign_keys ON.

CREATE TABLE resumable_jobs_new (
    id                    TEXT PRIMARY KEY,
    project_id            TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    host_id               TEXT NOT NULL,
    agent_id              TEXT NOT NULL,
    plugin_id             TEXT NOT NULL,
    method                TEXT NOT NULL,
    request_json          TEXT NOT NULL DEFAULT '{}',
    -- running   segments are being dispatched (next_run_at = due time)
    -- paused    transient failure / backoff; resumes from token
    -- waiting   agent offline; parked until the agent connects or the
    --           slow safety re-check horizon (next_run_at) elapses
    -- done      last segment returned no continuation
    -- failed    plugin error, or too many consecutive transient errors
    -- cancelled operator cancelled / host archived
    state                 TEXT NOT NULL CHECK (state IN ('running','paused','waiting','done','failed','cancelled')),
    token                 TEXT NOT NULL DEFAULT '',
    progress_done         INTEGER NOT NULL DEFAULT 0,
    progress_total        INTEGER NOT NULL DEFAULT 0,
    progress_note         TEXT NOT NULL DEFAULT '',
    segments              INTEGER NOT NULL DEFAULT 0,
    consecutive_failures  INTEGER NOT NULL DEFAULT 0,
    pause_ms              INTEGER NOT NULL DEFAULT 5000,
    error                 TEXT NOT NULL DEFAULT '',
    result                BLOB,
    schedule_id           TEXT NOT NULL DEFAULT '',
    created_by            TEXT NOT NULL DEFAULT '',
    created_at            INTEGER NOT NULL,
    updated_at            INTEGER NOT NULL,
    next_run_at           INTEGER NOT NULL,
    finished_at           INTEGER
);

INSERT INTO resumable_jobs_new SELECT * FROM resumable_jobs;
DROP TABLE resumable_jobs;
ALTER TABLE resumable_jobs_new RENAME TO resumable_jobs;

-- One active job per (agent, plugin, method); `waiting` counts as
-- active so a duplicate start is still rejected while an agent is
-- offline.
CREATE UNIQUE INDEX idx_resumable_jobs_one_active
    ON resumable_jobs(agent_id, plugin_id, method)
    WHERE state IN ('running','paused','waiting');

-- The tick's due-scan: state IN (active) AND next_run_at <= now,
-- ordered by next_run_at. Parked `waiting` rows sit far in the future
-- and never match until woken, so a tick reads only genuinely due rows.
CREATE INDEX idx_resumable_jobs_active_due
    ON resumable_jobs(next_run_at)
    WHERE state IN ('running','paused','waiting');

CREATE INDEX idx_resumable_jobs_project_created
    ON resumable_jobs(project_id, created_at DESC);

-- Panel query: a host/plugin/method's recent jobs (handler_resumable_jobs_v1).
CREATE INDEX idx_resumable_jobs_agent_plugin_method
    ON resumable_jobs(agent_id, plugin_id, method, created_at DESC);

-- Retention prune walks terminal jobs by finish time.
CREATE INDEX idx_resumable_jobs_finished
    ON resumable_jobs(finished_at)
    WHERE finished_at IS NOT NULL;
