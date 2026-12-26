-- platypus:contract servers up to v2.8.0 delete from agent_upgrade_batches with each project
--
-- Upgrades are bulk tasks since v2.2.0, and nothing has written this table since (#535).
DROP TABLE agent_upgrade_batches;
