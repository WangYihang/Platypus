-- Events of a project beyond alerts, told to channels (#549,
-- docs/design/alerts.md).
--
-- alert_channels.events: the events the channel is told of, separated by
-- commas, such as 'host.pending,terminal.opened'.
--
-- event_notices: what is to be told, like alert_notices. id is that of the
-- event, the same for every channel, and data the JSON of its fields as
-- they were when it happened.
--
-- Times are Unix milliseconds.

ALTER TABLE alert_channels ADD COLUMN events TEXT NOT NULL DEFAULT '';

CREATE TABLE event_notices (
    id          TEXT NOT NULL,
    channel_id  TEXT NOT NULL REFERENCES alert_channels(id) ON DELETE CASCADE,
    event       TEXT NOT NULL,
    at          BIGINT NOT NULL,
    data        TEXT NOT NULL,
    due_at      BIGINT NOT NULL,
    delivery_id TEXT REFERENCES alert_deliveries(id) ON DELETE CASCADE,
    PRIMARY KEY (channel_id, id)
);

CREATE INDEX idx_event_notices_waiting ON event_notices(channel_id, due_at) WHERE delivery_id IS NULL;
CREATE INDEX idx_event_notices_delivery ON event_notices(delivery_id);
