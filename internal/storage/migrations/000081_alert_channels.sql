-- Channels for alerts (#467, docs/design/alerts.md).
--
-- alert_channels: kind says how it sends and which settings it has, a JSON
-- object sealed with the key-encryption key. setting_names lists the ones
-- that are set and target says where it sends to; both may be shown.
-- next_send_at spaces the messages. last_error is '' once a message
-- arrived again.
--
-- alert_rule_channels: where a rule sends its alerts.
--
-- alert_deliveries: one message to one channel, kept as history.
--
-- alert_notices: what is to be told about an alert ('opened', 'resolved'),
-- written with the alert itself. It waits for due_at, then joins the
-- channel's next message, delivery_id. round counts how often the alert
-- opened anew for the channel.
--
-- Times are Unix milliseconds.

CREATE TABLE alert_channels (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL,
    target          TEXT NOT NULL,
    setting_names   TEXT NOT NULL,
    settings        TEXT NOT NULL,
    enabled         BIGINT NOT NULL,
    next_send_at    BIGINT NOT NULL DEFAULT 0,
    last_ok_at      BIGINT NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    last_error_at   BIGINT NOT NULL DEFAULT 0,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    updated_by      TEXT NOT NULL DEFAULT '',
    updated_at      BIGINT NOT NULL
);

CREATE INDEX idx_alert_channels_project ON alert_channels(project_id, created_at, id);

CREATE TABLE alert_rule_channels (
    rule_id    TEXT NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL REFERENCES alert_channels(id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, channel_id)
);

CREATE INDEX idx_alert_rule_channels_channel ON alert_rule_channels(channel_id);

CREATE TABLE alert_deliveries (
    id              TEXT PRIMARY KEY,
    channel_id      TEXT NOT NULL REFERENCES alert_channels(id) ON DELETE CASCADE,
    state           TEXT NOT NULL,
    attempts        BIGINT NOT NULL DEFAULT 0,
    next_attempt_at BIGINT NOT NULL,
    error           TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    finished_at     BIGINT
);

CREATE INDEX idx_alert_deliveries_channel ON alert_deliveries(channel_id);
CREATE INDEX idx_alert_deliveries_pending ON alert_deliveries(channel_id, next_attempt_at) WHERE state = 'pending';
CREATE INDEX idx_alert_deliveries_finished ON alert_deliveries(finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE alert_notices (
    alert_id    TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    event       TEXT NOT NULL,
    channel_id  TEXT NOT NULL REFERENCES alert_channels(id) ON DELETE CASCADE,
    round       BIGINT NOT NULL,
    due_at      BIGINT NOT NULL,
    delivery_id TEXT REFERENCES alert_deliveries(id) ON DELETE CASCADE,
    PRIMARY KEY (alert_id, channel_id, event, round)
);

CREATE INDEX idx_alert_notices_delivery ON alert_notices(delivery_id);
CREATE INDEX idx_alert_notices_waiting ON alert_notices(channel_id, due_at) WHERE delivery_id IS NULL;

UPDATE permissions SET description = 'Change alert rules and channels.' WHERE slug = 'alerts:manage';
