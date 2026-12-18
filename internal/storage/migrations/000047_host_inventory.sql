-- Host environment snapshots + recorded user command history.
--
-- host_env_snapshots keeps the latest complete environment inventory for
-- a host (process environments + environment/shell startup files). One
-- row per host: each collection replaces the previous snapshot, so the
-- table stays bounded even when agents reconnect often.
--
-- host_command_history accumulates parsed command-history entries across
-- collections. The unique key (host_id, source_path, entry_index,
-- command_hash) makes re-scanning an unchanged history file idempotent:
-- existing rows only refresh last_seen_at_unix, while new lines appended
-- to the file become new rows. Rotated files with different commands at
-- the same index still insert because command_hash is part of the key.

CREATE TABLE host_env_snapshots (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL
);

CREATE INDEX idx_host_env_snapshots_project
    ON host_env_snapshots(project_id);

CREATE TABLE host_command_history (
    id                  TEXT PRIMARY KEY,
    host_id             TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id          TEXT NOT NULL,
    username            TEXT NOT NULL DEFAULT '',
    shell               TEXT NOT NULL DEFAULT '',
    source_path         TEXT NOT NULL,
    entry_index         INTEGER NOT NULL,
    line_no             INTEGER NOT NULL DEFAULT 0,
    occurred_at_unix    INTEGER NOT NULL DEFAULT 0,
    command             TEXT NOT NULL,
    command_hash        TEXT NOT NULL,
    first_seen_at_unix  INTEGER NOT NULL,
    last_seen_at_unix   INTEGER NOT NULL,
    UNIQUE (host_id, source_path, entry_index, command_hash)
);

CREATE INDEX idx_host_command_history_host_time
    ON host_command_history(host_id, occurred_at_unix, first_seen_at_unix);
