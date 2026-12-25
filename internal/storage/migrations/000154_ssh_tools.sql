-- People's own ssh, scp, rsync and editors (#669, docs/design/ssh-tools.md).
--
-- ssh_enabled: the project's switch, on by default: it needs hosts:exec, and who
-- has that may do the same in a terminal.

ALTER TABLE projects ADD COLUMN ssh_enabled BIGINT NOT NULL DEFAULT 1;
