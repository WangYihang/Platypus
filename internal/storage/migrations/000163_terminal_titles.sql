-- Terminals from the command line (#701, docs/design/terminal-cli.md).
--
-- Of a kept terminal: title is what a program called its window, for the list
-- of its user. sign_in is the session that had it last, with which it ends.

ALTER TABLE host_work ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE host_work ADD COLUMN sign_in TEXT NOT NULL DEFAULT '';
