-- People who were deleted (docs/design/deleted-people.md). Their row stays, so
-- that the history keeps their name.
--
-- users.deleted_at: when, in ms; 0 for everybody else.

ALTER TABLE users ADD COLUMN deleted_at BIGINT NOT NULL DEFAULT 0;
