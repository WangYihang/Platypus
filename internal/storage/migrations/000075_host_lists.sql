-- Host comparison (#473): the installed packages, services and listening
-- ports last read from a host, so that hosts can be compared page by
-- page and while they are offline.
--
-- They are read on request only; each table has one row per host, which
-- the next read replaces, and the columns of host_env_snapshots
-- (snapshotStore).

CREATE TABLE host_package_lists (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE host_service_lists (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE host_listener_lists (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         INTEGER NOT NULL DEFAULT 0
);
