-- 000037_resumable_jobs.up.sql — server-driven resumable plugin jobs
-- (#404) and their optional schedules.
--
-- A resumable job is plugin work that cannot finish inside one
-- invocation. The server invokes the plugin segment by segment; each
-- segment returns the cumulative result so far plus, while work
-- remains, a continuation token + progress. The protocol lives in
-- proto/v2/plugin.proto (PluginContinuation) and
-- docs/plugins/RESUMABLE_JOBS.md; the runner in internal/resumable.
--
--   resumable_jobs           one row per job (one "round" of work)
--   resumable_job_schedules  one row per recurring / one-off trigger
--
-- Only the LATEST cumulative result is kept (result BLOB), never a
-- history of segment results: merging is the plugin's business.
--
-- Every *_at column is unix MILLISECONDS: the default pause between
-- segments is 5 s, so second granularity would be too coarse.

CREATE TABLE resumable_jobs (
    id                    TEXT PRIMARY KEY,
    project_id            TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    -- host_id is the stable identity for the UI; agent_id is what the
    -- server dials. Both are captured at start time.
    host_id               TEXT NOT NULL,
    agent_id              TEXT NOT NULL,
    plugin_id             TEXT NOT NULL,
    method                TEXT NOT NULL,
    -- Operator request (JSON object). The runner adds the continuation
    -- token on every segment after the first; the stored request never
    -- carries it.
    request_json          TEXT NOT NULL DEFAULT '{}',
    -- running   segments are being dispatched (next_run_at = due time)
    -- paused    agent offline / transient failure; resumes from token
    -- done      last segment returned no continuation
    -- failed    plugin error, or too many consecutive transient errors
    -- cancelled operator cancelled
    state                 TEXT NOT NULL CHECK (state IN ('running','paused','done','failed','cancelled')),
    token                 TEXT NOT NULL DEFAULT '',
    progress_done         INTEGER NOT NULL DEFAULT 0,
    progress_total        INTEGER NOT NULL DEFAULT 0,
    progress_note         TEXT NOT NULL DEFAULT '',
    segments              INTEGER NOT NULL DEFAULT 0,
    consecutive_failures  INTEGER NOT NULL DEFAULT 0,
    pause_ms              INTEGER NOT NULL DEFAULT 5000,
    error                 TEXT NOT NULL DEFAULT '',
    -- Latest cumulative result as returned by the last segment.
    result                BLOB,
    schedule_id           TEXT NOT NULL DEFAULT '',
    created_by            TEXT NOT NULL DEFAULT '',
    created_at            INTEGER NOT NULL,
    updated_at            INTEGER NOT NULL,
    next_run_at           INTEGER NOT NULL,
    finished_at           INTEGER
);

-- One active (running / paused) job per (agent, plugin, method). The
-- runner relies on this to reject a duplicate start atomically.
CREATE UNIQUE INDEX idx_resumable_jobs_one_active
    ON resumable_jobs(agent_id, plugin_id, method)
    WHERE state IN ('running','paused');
CREATE INDEX idx_resumable_jobs_project_created
    ON resumable_jobs(project_id, created_at DESC);
CREATE INDEX idx_resumable_jobs_active_due
    ON resumable_jobs(next_run_at)
    WHERE state IN ('running','paused');

CREATE TABLE resumable_job_schedules (
    id                TEXT PRIMARY KEY,
    project_id        TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    -- '' = every approved, non-archived host in the project that has
    -- an agent at fire time; otherwise one specific agent.
    agent_id          TEXT NOT NULL DEFAULT '',
    plugin_id         TEXT NOT NULL,
    method            TEXT NOT NULL,
    request_json      TEXT NOT NULL DEFAULT '{}',
    pause_ms          INTEGER NOT NULL DEFAULT 5000,
    -- once | hourly | daily | weekly
    every             TEXT NOT NULL CHECK (every IN ('once','hourly','daily','weekly')),
    enabled           INTEGER NOT NULL DEFAULT 1,
    next_run_at       INTEGER NOT NULL,
    last_run_at       INTEGER,
    created_by        TEXT NOT NULL DEFAULT '',
    created_at        INTEGER NOT NULL
);

CREATE INDEX idx_resumable_job_schedules_due
    ON resumable_job_schedules(next_run_at)
    WHERE enabled = 1;
CREATE INDEX idx_resumable_job_schedules_project
    ON resumable_job_schedules(project_id, created_at DESC);
