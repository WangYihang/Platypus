-- Scripts that run once on each new host (#649). script_new_hosts has the hosts
-- that are not new to a script any more: task_id is the run on the host, '' for
-- one that was there before. retry_at is when it may run again because nothing
-- was sent to the host, 0 never. Times are Unix milliseconds.
ALTER TABLE scripts ADD COLUMN new_hosts BIGINT NOT NULL DEFAULT 0;
ALTER TABLE bulk_tasks ADD COLUMN new_hosts BIGINT NOT NULL DEFAULT 0;

CREATE TABLE script_new_hosts (
    script_id TEXT NOT NULL REFERENCES scripts(id) ON DELETE CASCADE,
    host_id   TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    task_id   TEXT NOT NULL DEFAULT '',
    retry_at  BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (script_id, host_id)
);

CREATE INDEX idx_script_new_hosts_host ON script_new_hosts(host_id);
CREATE INDEX idx_script_new_hosts_task ON script_new_hosts(task_id) WHERE task_id <> '';
CREATE INDEX idx_bulk_task_hosts_host ON bulk_task_hosts(host_id, task_id);
