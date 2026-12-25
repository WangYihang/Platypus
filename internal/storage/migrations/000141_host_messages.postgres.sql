-- Messages that say more about a host (#673, docs/design/unified-messages.md).
--
-- host_presence.was: a host as it was when it was recorded offline, JSON of
-- HostBefore. Connecting again overwrites the values of hosts.
--
-- alert_channels.time_zone: the times in a channel's messages, an IANA name.
-- A weekly summary had one of its own.

ALTER TABLE host_presence ADD COLUMN was TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_channels ADD COLUMN time_zone TEXT NOT NULL DEFAULT 'UTC';
UPDATE alert_channels SET time_zone = COALESCE(CAST(summary AS json) ->> 'time_zone', 'UTC') WHERE summary <> '';
