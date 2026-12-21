-- Installed-plugin snapshot (#475): host_plugins doubles as the
-- server's cache of what each agent last reported installed, so the
-- fleet's available plugin updates can be listed without asking every
-- agent. The server rewrites a host's rows whenever it lists that
-- agent's plugins (on connect, from the plugin list, and around
-- installs, upgrades and uninstalls); a plugin the agent no longer
-- reports is marked 'removed'. It is a cache only: grants and scope
-- diffs are always decided on a live list from the agent.
--
-- publisher_key_id: the key id the agent reports for the plugin ('' if
-- it reported none). declared_scopes: the installed manifest's
-- capability scopes as JSON ([] of {family, paths, commands, hosts}),
-- '' when the agent did not report them (built before #475). enabled:
-- 0/1. reported_at_unix: when the row was last written from an
-- agent's report.

ALTER TABLE host_plugins ADD COLUMN publisher_key_id TEXT NOT NULL DEFAULT '';
ALTER TABLE host_plugins ADD COLUMN declared_scopes TEXT NOT NULL DEFAULT '';
ALTER TABLE host_plugins ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1));
ALTER TABLE host_plugins ADD COLUMN reported_at_unix INTEGER NOT NULL DEFAULT 0;

CREATE INDEX idx_host_plugins_by_plugin_state ON host_plugins(plugin_id, state, host_id);
