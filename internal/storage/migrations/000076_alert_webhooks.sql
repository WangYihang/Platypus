-- Webhooks for alerts (#467, docs/design/alerts.md).
--
-- alert_webhooks: url and signing_key are sealed with the key-encryption
-- key; host is the part of the URL that is shown. last_attempt_at spaces
-- the messages. last_error is '' once a message arrived again.
--
-- alert_rule_webhooks: where a rule sends its alerts.
--
-- alert_deliveries: one message to one webhook, kept as history.
--
-- alert_notices: what is to be told about an alert, once per webhook and
-- event ('opened', 'resolved'), written with the alert itself. It waits
-- for due_at, then joins the webhook's next message, delivery_id.
--
-- Times are Unix milliseconds.

CREATE TABLE alert_webhooks (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    format          TEXT NOT NULL,
    host            TEXT NOT NULL,
    url             TEXT NOT NULL,
    signing_key     TEXT NOT NULL DEFAULT '',
    enabled         BIGINT NOT NULL,
    last_attempt_at BIGINT NOT NULL DEFAULT 0,
    last_ok_at      BIGINT NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    last_error_at   BIGINT NOT NULL DEFAULT 0,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    updated_by      TEXT NOT NULL DEFAULT '',
    updated_at      BIGINT NOT NULL
);

CREATE INDEX idx_alert_webhooks_project ON alert_webhooks(project_id, created_at, id);

CREATE TABLE alert_rule_webhooks (
    rule_id    TEXT NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
    webhook_id TEXT NOT NULL REFERENCES alert_webhooks(id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, webhook_id)
);

CREATE INDEX idx_alert_rule_webhooks_webhook ON alert_rule_webhooks(webhook_id);

CREATE TABLE alert_deliveries (
    id              TEXT PRIMARY KEY,
    webhook_id      TEXT NOT NULL REFERENCES alert_webhooks(id) ON DELETE CASCADE,
    state           TEXT NOT NULL,
    attempts        BIGINT NOT NULL DEFAULT 0,
    next_attempt_at BIGINT NOT NULL,
    status_code     BIGINT NOT NULL DEFAULT 0,
    error           TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    finished_at     BIGINT
);

CREATE INDEX idx_alert_deliveries_webhook ON alert_deliveries(webhook_id);
CREATE INDEX idx_alert_deliveries_pending ON alert_deliveries(webhook_id, next_attempt_at) WHERE state = 'pending';
CREATE INDEX idx_alert_deliveries_finished ON alert_deliveries(finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE alert_notices (
    alert_id    TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    event       TEXT NOT NULL,
    webhook_id  TEXT NOT NULL REFERENCES alert_webhooks(id) ON DELETE CASCADE,
    due_at      BIGINT NOT NULL,
    delivery_id TEXT REFERENCES alert_deliveries(id) ON DELETE CASCADE,
    PRIMARY KEY (alert_id, event, webhook_id)
);

CREATE INDEX idx_alert_notices_delivery ON alert_notices(delivery_id);
CREATE INDEX idx_alert_notices_waiting ON alert_notices(webhook_id, due_at) WHERE delivery_id IS NULL;
