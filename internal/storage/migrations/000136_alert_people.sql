-- Who takes care of an alert, and what people wrote about it (#655,
-- docs/design/working-together.md).
--
-- alerts.taken_by: the user who works on it, '' for nobody. It stays when the
-- alert ends, as a record. alert_notices may have the events 'taken' and
-- 'released' too; these have a round of their own, the next of the channel.
--
-- alert_comments: plain text. user_id has no foreign key, so that a comment
-- outlives its author. Times are Unix milliseconds.

ALTER TABLE alerts ADD COLUMN taken_by TEXT NOT NULL DEFAULT '';
ALTER TABLE alerts ADD COLUMN taken_at BIGINT NOT NULL DEFAULT 0;

CREATE TABLE alert_comments (
    id         TEXT PRIMARY KEY,
    alert_id   TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL,
    body       TEXT NOT NULL,
    created_at BIGINT NOT NULL
);

CREATE INDEX idx_alert_comments_alert ON alert_comments(alert_id, created_at, id);
