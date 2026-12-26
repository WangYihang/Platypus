-- Nothing has written this table since v2.2.0, where upgrades became bulk tasks
-- (#535). The table itself has to stay for one more release: servers up to v2.8.0
-- delete from it with each project, also after going back to them.
DELETE FROM agent_upgrade_batches;
