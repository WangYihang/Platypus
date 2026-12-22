-- PostgreSQL body of 000073_host_lists.sql (BIGINT columns); the tables
-- are described there.

CREATE TABLE host_package_lists (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix BIGINT NOT NULL,
    updated_at_unix   BIGINT NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE host_service_lists (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix BIGINT NOT NULL,
    updated_at_unix   BIGINT NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE host_listener_lists (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix BIGINT NOT NULL,
    updated_at_unix   BIGINT NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         BIGINT NOT NULL DEFAULT 0
);
