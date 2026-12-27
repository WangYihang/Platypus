-- What the agent measured of the way it left for a better one, and of that one:
-- the reason of the change in numbers. NULL if the link before had failed, or the
-- agent did not say.
--
-- was_rtt_ms, new_rtt_ms: from the agent to the server and back.
-- was_load, new_load: connections that the busiest host on the way carried.

ALTER TABLE sessions ADD COLUMN was_rtt_ms BIGINT;
ALTER TABLE sessions ADD COLUMN new_rtt_ms BIGINT;
ALTER TABLE sessions ADD COLUMN was_load BIGINT;
ALTER TABLE sessions ADD COLUMN new_load BIGINT;
