-- Hosts that reach the server through other hosts (#595, docs/design/mesh.md).
--
-- projects.relay_enabled: the project's switch, off by default.
--
-- host_relay: never is set by a person: the host carries nobody. The others
-- come from the host's agent when it connects: addrs, a JSON array of where it
-- carries others, refuses, that it was started to carry nobody, next_agent_id, the host its link goes through, '' if it
-- goes to the server directly, and since_unix, when that changed. A table of its own, as a change of it does not
-- change the list of hosts.
--
-- relay_ticket: a new host that does not reach the server gets there through
-- another one with the ticket of its install command. The hosts and this table
-- know its SHA-256 only. Good for an hour, or until the command is revoked.

ALTER TABLE projects ADD COLUMN relay_enabled BIGINT NOT NULL DEFAULT 0;

CREATE TABLE host_relay (
    host_id       TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    never         BIGINT NOT NULL DEFAULT 0,
    refuses       BIGINT NOT NULL DEFAULT 0,
    addrs         TEXT NOT NULL DEFAULT '[]',
    next_agent_id TEXT NOT NULL DEFAULT '',
    since_unix    BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE relay_ticket (
    download_id  TEXT PRIMARY KEY REFERENCES install_download_tokens(download_id) ON DELETE CASCADE,
    hash         TEXT NOT NULL,
    expires_unix BIGINT NOT NULL
);
