-- Templates of one's own for messages about a host (#673,
-- docs/design/unified-messages.md).
--
-- alert_channels.host_template: JSON of HostTemplate, '' for the built-in
-- message.

ALTER TABLE alert_channels ADD COLUMN host_template TEXT NOT NULL DEFAULT '';
