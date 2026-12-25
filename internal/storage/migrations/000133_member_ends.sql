-- Access to a project that ends by itself (#653, docs/design/invite-and-end.md).
-- ends_at is in Unix milliseconds, 0 for never. From then on every query leaves
-- the member out; the leader deletes the row a little later.
ALTER TABLE project_members ADD COLUMN ends_at BIGINT NOT NULL DEFAULT 0;
