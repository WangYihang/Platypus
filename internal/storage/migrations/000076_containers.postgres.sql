-- PostgreSQL body of 000076_containers.sql (BIGINT columns, trigger
-- function of the baseline); the tables are described there.

ALTER TABLE inventory_policies ADD COLUMN collect_containers BIGINT NOT NULL DEFAULT 1;

CREATE TABLE host_containers (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix BIGINT NOT NULL,
    updated_at_unix   BIGINT NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_containers_project ON host_containers(project_id);

CREATE TABLE host_container_items (
    host_id      TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    seq          BIGINT NOT NULL,
    runtime      TEXT NOT NULL,
    container_id TEXT NOT NULL,
    name         TEXT NOT NULL,
    pod          TEXT NOT NULL DEFAULT '',
    image        TEXT NOT NULL,
    state        TEXT NOT NULL,
    command      TEXT NOT NULL DEFAULT '',
    flags        TEXT NOT NULL DEFAULT '',
    details      TEXT NOT NULL,
    PRIMARY KEY (host_id, seq)
);

CREATE TABLE host_container_images (
    host_id    TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    seq        BIGINT NOT NULL,
    runtime    TEXT NOT NULL,
    image_id   TEXT NOT NULL,
    tags       TEXT NOT NULL DEFAULT '',
    containers BIGINT NOT NULL DEFAULT 0,
    details    TEXT NOT NULL,
    PRIMARY KEY (host_id, seq)
);

CREATE TRIGGER host_list_rev_containers_insert AFTER INSERT ON host_containers
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_containers_update AFTER UPDATE ON host_containers
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_containers_delete AFTER DELETE ON host_containers
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
