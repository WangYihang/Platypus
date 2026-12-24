-- Who made the link with which a user joined (#657): the id of that user, who may
-- be deleted since. Empty for a user who did not join with a link.
ALTER TABLE users ADD COLUMN invited_by TEXT NOT NULL DEFAULT '';
