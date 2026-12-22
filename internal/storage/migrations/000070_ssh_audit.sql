-- SSH audit inventory (#444): what the sys-ssh-audit collector found on
-- a host.
--
-- host_ssh_audits keeps the latest snapshot per host: the sshd
-- configuration and the accounts with their ~/.ssh, without the public
-- keys. It has the columns of host_env_snapshots (snapshotStore).
--
-- host_ssh_keys holds the authorized keys and the host keys of that
-- snapshot, one row each, so a key can be looked up over a project's
-- hosts by fingerprint. Each collection replaces a host's rows.
--
-- host_ssh_findings holds what internal/sshaudit concluded from them.
-- The Security findings list them beside the latest scan's; id is
-- "<host id>:<check id>", so it is stable over collections.
--
-- A host's audit counts in its severity badge while the policy collects
-- it, so writing an audit or a policy moves the project's host-list
-- revision (000044).

ALTER TABLE inventory_policies ADD COLUMN collect_ssh_audit INTEGER NOT NULL DEFAULT 1;

CREATE TABLE host_ssh_audits (
    host_id           TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    project_id        TEXT NOT NULL,
    collected_at_unix INTEGER NOT NULL,
    updated_at_unix   INTEGER NOT NULL,
    payload           TEXT NOT NULL,
    payload_encoding  TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    raw_bytes         INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_host_ssh_audits_project ON host_ssh_audits(project_id);

CREATE TABLE host_ssh_keys (
    host_id     TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    seq         INTEGER NOT NULL,
    project_id  TEXT NOT NULL,
    kind        TEXT NOT NULL,
    username    TEXT NOT NULL DEFAULT '',
    path        TEXT NOT NULL,
    line        INTEGER NOT NULL DEFAULT 0,
    key_type    TEXT NOT NULL,
    bits        INTEGER NOT NULL DEFAULT 0,
    fingerprint TEXT NOT NULL,
    comment     TEXT NOT NULL DEFAULT '',
    options     TEXT NOT NULL DEFAULT '',
    truncated   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (host_id, seq)
);

CREATE INDEX idx_host_ssh_keys_fingerprint
    ON host_ssh_keys(project_id, fingerprint, host_id, seq);

CREATE TABLE host_ssh_findings (
    id              TEXT PRIMARY KEY,
    host_id         TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    project_id      TEXT NOT NULL,
    check_id        TEXT NOT NULL,
    category        TEXT NOT NULL,
    severity        TEXT NOT NULL,
    severity_rank   INTEGER NOT NULL,
    confidence      TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL,
    evidence        TEXT NOT NULL,
    remediation     TEXT NOT NULL,
    scanned_at_unix INTEGER NOT NULL
);

CREATE INDEX idx_host_ssh_findings_host
    ON host_ssh_findings(host_id, severity_rank, id);

CREATE TRIGGER host_list_rev_ssh_audit_insert AFTER INSERT ON host_ssh_audits BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_ssh_audit_update AFTER UPDATE ON host_ssh_audits BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_ssh_audit_delete AFTER DELETE ON host_ssh_audits BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_inventory_policy_insert AFTER INSERT ON inventory_policies BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_inventory_policy_update AFTER UPDATE ON inventory_policies BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_inventory_policy_delete AFTER DELETE ON inventory_policies BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
