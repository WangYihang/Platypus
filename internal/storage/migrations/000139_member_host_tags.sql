-- Access to chosen hosts of a project, by tag (#612, docs/design/access-by-tag.md).
--
-- host_tags: the tags that a host must have, all of them, for the member to
-- see it, as a JSON list of "key" or "key=value". '' for every host.

ALTER TABLE project_members ADD COLUMN host_tags TEXT NOT NULL DEFAULT '';
