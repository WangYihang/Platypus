-- PostgreSQL body of 000045_cluster_replicas.sql (TIMESTAMPTZ / BIGINT).
-- Multi-replica servers (#425). Additive only (#438): new tables and
-- nullable columns, nothing dropped or rebuilt.
--
-- server_replicas: one row per server replica, its heartbeat refreshed
-- every few seconds. A replica whose heartbeat_at is older than the
-- liveness window is dead; rows it owns elsewhere (agent presence,
-- recordings, sessions) are then cleaned up by the leader.
CREATE TABLE server_replicas (
    id            TEXT PRIMARY KEY,
    boot_id       TEXT NOT NULL,
    addr          TEXT NOT NULL DEFAULT '',
    version       TEXT NOT NULL DEFAULT '',
    proto_version BIGINT NOT NULL DEFAULT 0,
    draining      BIGINT NOT NULL DEFAULT 0,
    started_at    TIMESTAMPTZ NOT NULL,
    heartbeat_at  TIMESTAMPTZ NOT NULL
);

-- agent_link_presence: which replica holds each agent's live link. A
-- request for an agent connected elsewhere is forwarded to that
-- replica. Rows of a dead replica are ignored (joined against its
-- heartbeat) and swept by the leader.
CREATE TABLE agent_link_presence (
    agent_id        TEXT PRIMARY KEY,
    replica_id      TEXT NOT NULL,
    link_session_id TEXT NOT NULL,
    connected_at    TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_agent_link_presence_replica ON agent_link_presence(replica_id);

-- cluster_leases: named leases for singleton work (leader election).
-- epoch goes up on every change of holder, so a holder renews only the
-- lease it acquired.
CREATE TABLE cluster_leases (
    name        TEXT PRIMARY KEY,
    holder      TEXT NOT NULL,
    epoch       BIGINT NOT NULL,
    acquired_at TIMESTAMPTZ NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL
);

-- ws_tickets: one-shot WebSocket tickets, shared so a ticket minted on
-- one replica opens a socket on another. Only the ticket's SHA-256 is
-- stored; token_id / user_id let a revocation drop the tickets minted
-- with that token or for that user.
CREATE TABLE ws_tickets (
    ticket_hash TEXT PRIMARY KEY,
    token_id    TEXT NOT NULL DEFAULT '',
    user_id     TEXT NOT NULL DEFAULT '',
    principal   TEXT,
    expires_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_ws_tickets_expires ON ws_tickets(expires_at);

-- agent_upgrade_batches: bulk agent upgrades (#408), run by the replica
-- that accepted them and readable from every replica. state is the
-- batch as the API returns it (JSON). A batch whose owner replica dies
-- is closed by the leader.
CREATE TABLE agent_upgrade_batches (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL,
    owner_replica TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL,
    state      TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_agent_upgrade_batches_status ON agent_upgrade_batches(status, created_at);

-- The replica that owns an open terminal recording / agent session, so
-- a restarting replica closes only its own (or a dead replica's) rows.
-- NULL: written by a single-replica server or before this migration.
ALTER TABLE terminal_recordings ADD COLUMN replica_id TEXT;
ALTER TABLE sessions ADD COLUMN replica_id TEXT;
