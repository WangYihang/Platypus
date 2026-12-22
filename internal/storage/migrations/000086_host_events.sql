-- Hosts that go online or offline, told to channels (#541,
-- docs/design/alerts.md).
--
-- alert_channels.host_events: whether the channel is told.
--
-- host_presence: the state of a host that channels were last told, or
-- would have been. A host without a row counts as offline.
--
-- host_notices: what is to be told, like alert_notices. A host has one at
-- most that waits for a channel's next message, with its latest state. at
-- is since when; the name is kept for a host that is deleted.
--
-- Times are Unix milliseconds.

ALTER TABLE alert_channels ADD COLUMN host_events BIGINT NOT NULL DEFAULT 0;

CREATE TABLE host_presence (
    host_id    TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    online     BIGINT NOT NULL,
    changed_at BIGINT NOT NULL
);

CREATE TABLE host_notices (
    channel_id  TEXT NOT NULL REFERENCES alert_channels(id) ON DELETE CASCADE,
    host_id     TEXT NOT NULL,
    hostname    TEXT NOT NULL,
    online      BIGINT NOT NULL,
    at          BIGINT NOT NULL,
    noted_at    BIGINT NOT NULL,
    due_at      BIGINT NOT NULL,
    delivery_id TEXT REFERENCES alert_deliveries(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_host_notices_waiting ON host_notices(channel_id, host_id) WHERE delivery_id IS NULL;
CREATE INDEX idx_host_notices_host ON host_notices(channel_id, host_id, noted_at);
CREATE INDEX idx_host_notices_delivery ON host_notices(delivery_id);

CREATE INDEX idx_alert_deliveries_channel_created ON alert_deliveries(channel_id, created_at, id);
