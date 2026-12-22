-- Container inventory (#446): the containers and images that Docker, Podman
-- or, over crictl, containerd and CRI-O have on a host.
--
-- host_containers keeps the head of the latest collection per host: what
-- each runtime said and what could not be read. It has the columns of
-- host_env_snapshots (snapshotStore).
--
-- host_container_items and host_container_images hold the items of that
-- collection, one row each; flags is ",a,b," or empty, tags has one a
-- line, containers is how many use the image, and details the rest as
-- JSON. Each collection replaces a host's rows. The findings are in
-- host_inventory_findings (000074).

ALTER TABLE inventory_policies ADD COLUMN collect_containers INTEGER NOT NULL DEFAULT 1;

CREATE TABLE host_containers (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_containers_project ON host_containers(project_id);

CREATE TABLE host_container_items (
    host_id      TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    seq          INTEGER NOT NULL,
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
    seq        INTEGER NOT NULL,
    runtime    TEXT NOT NULL,
    image_id   TEXT NOT NULL,
    tags       TEXT NOT NULL DEFAULT '',
    containers INTEGER NOT NULL DEFAULT 0,
    details    TEXT NOT NULL,
    PRIMARY KEY (host_id, seq)
);

CREATE TRIGGER host_list_rev_containers_insert AFTER INSERT ON host_containers BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_containers_update AFTER UPDATE ON host_containers BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_containers_delete AFTER DELETE ON host_containers BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
