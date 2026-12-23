-- Machines on the networks of a project's hosts, with or without an agent
-- (#490, docs/design/network-discovery.md).
--
-- What a host knew at its last collection is in host_audits and
-- host_audit_items (000088). network_machines is what a project knows from all
-- of them, over time: one row for each network card (MAC). It says things about
-- people's devices too, so collecting is off unless someone switches it on.

ALTER TABLE inventory_policies ADD COLUMN collect_neighbours BIGINT NOT NULL DEFAULT 0;

-- The MACs and IP addresses by which others see a host.
CREATE TABLE host_addresses (
    host_id TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    address TEXT NOT NULL,
    PRIMARY KEY (host_id, address)
);

CREATE INDEX idx_host_addresses_address ON host_addresses(address);

INSERT INTO host_addresses (host_id, address)
SELECT id, primary_mac FROM hosts WHERE primary_mac <> ''
UNION
SELECT id, primary_ip FROM hosts WHERE primary_ip <> '';

CREATE TABLE network_machines (
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    mac             TEXT NOT NULL,
    router          BIGINT NOT NULL DEFAULT 0,
    first_seen_unix BIGINT NOT NULL,
    last_seen_unix  BIGINT NOT NULL,
    -- The host that saw it last; it may be gone.
    last_host_id    TEXT NOT NULL,
    -- Someone knows what it is.
    expected        BIGINT NOT NULL DEFAULT 0,
    note            TEXT NOT NULL DEFAULT '',
    marked_by       TEXT NOT NULL DEFAULT '',
    marked_at_unix  BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (project_id, mac)
);

CREATE INDEX idx_network_machines_seen ON network_machines(project_id, last_seen_unix, mac);

-- Which hosts saw a machine at their last collection: the name of these items
-- begins with the MAC.
CREATE INDEX idx_host_audit_items_neighbour ON host_audit_items(substr(name, 1, 17)) WHERE kind = 'neighbours';

CREATE TABLE network_machine_addresses (
    project_id      TEXT NOT NULL,
    mac             TEXT NOT NULL,
    address         TEXT NOT NULL,
    first_seen_unix BIGINT NOT NULL,
    last_seen_unix  BIGINT NOT NULL,
    PRIMARY KEY (project_id, mac, address),
    FOREIGN KEY (project_id, mac) REFERENCES network_machines(project_id, mac) ON DELETE CASCADE
);
