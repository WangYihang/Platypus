-- Round trip between the server and a host's agent, in milliseconds,
-- measured on the live link and written by the heartbeat together with
-- last_seen_at. NULL until measured; it means something only while the
-- host is online. Like last_seen_at it is not in the update trigger of
-- host_list_revs (000044), so a heartbeat does not move the revision.
-- BIGINT is portable, so PostgreSQL needs no body of its own.
ALTER TABLE hosts ADD COLUMN latency_ms BIGINT;
