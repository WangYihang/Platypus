-- What a successful inventory collection could not cover (#511, #512).
--
-- last_warnings holds, one per line, the notes of the last successful
-- collection of the kind: for command history the homes and files
-- that could not be read (permission denied, a symlink out of the
-- collector's scope, a file over the read limit). A failed attempt
-- keeps the previous value, like last_success_unix. '' is none.

ALTER TABLE host_inventory_status ADD COLUMN last_warnings TEXT NOT NULL DEFAULT '';
