-- The way of each link, so that the topology of the past can be shown (#678,
-- docs/design/relay-history.md). An agent that takes another way makes a new
-- link, so there is a row for each way already.
--
-- via_host_id: the host that the link goes through, '' if it goes to the server
-- directly, NULL in rows from before. A host that is not known is its agent id.
-- why: why the agent made this link, a word of internal/link, '' if not said.
-- rtt_ms: a round trip, first after the start and last at the end.
-- ended_by: who said when it ended, a word of internal/storage.

ALTER TABLE sessions ADD COLUMN via_host_id TEXT;
ALTER TABLE sessions ADD COLUMN why TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN rtt_ms BIGINT;
ALTER TABLE sessions ADD COLUMN ended_by TEXT NOT NULL DEFAULT '';
