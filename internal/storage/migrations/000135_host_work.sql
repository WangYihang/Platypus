-- Who works on a host now (#656, docs/design/working-together.md).
--
-- host_work: an open terminal or desktop, a running transfer or command. The
-- replica that holds it writes the row and deletes it at the end; the rows of
-- one that is gone are deleted like those of tunnels. Tunnels, tasks and
-- uploads in parts have tables of their own. started_at is Unix milliseconds.

CREATE TABLE host_work (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    host_id    TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    replica_id TEXT NOT NULL DEFAULT '',
    started_at BIGINT NOT NULL
);

CREATE INDEX idx_host_work_project ON host_work(project_id, host_id);
