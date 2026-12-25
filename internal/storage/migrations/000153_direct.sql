-- projects.direct_enabled: files of the project may go directly between a host
-- and the computer of a user (#646, docs/design/direct-connection.md). Off by
-- default; the server has a switch too.
ALTER TABLE projects ADD COLUMN direct_enabled BIGINT NOT NULL DEFAULT 0;
