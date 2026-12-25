-- Files that were dropped on a terminal or a desktop (#674). host_user is the
-- user of the host whom such an upload belongs to, also when it goes on or
-- starts again, and '' for every other upload. host_user_kind says how the
-- agent has their rights: user, signed_in (at a desktop of Windows), or '' if
-- it runs as that user itself. origin is terminal, desktop or ''. exact is 1 if
-- no link may be followed on the way to the file.
ALTER TABLE file_transfers ADD COLUMN host_user TEXT NOT NULL DEFAULT '';
ALTER TABLE file_transfers ADD COLUMN host_user_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE file_transfers ADD COLUMN origin TEXT NOT NULL DEFAULT '';
ALTER TABLE file_transfers ADD COLUMN exact BIGINT NOT NULL DEFAULT 0;
