-- 000038_agent_support.up.sql — know what each agent can run (#406).
--
-- A wasm plugin's host imports are resolved when the agent loads it.
-- A plugin built against a host function an agent does not register
-- (host_fs_listdir_page, added by #403, is the first) cannot load
-- there, and nothing used to stop the server pushing it.
--
-- hosts.agent_support is the agent's own advertisement, as JSON:
--   {"host_functions": ["host_log", ...], "features": ["plugin_continuation"]}
-- refreshed on enroll and on every SysInfo refresh. NULL means the
-- agent never advertised (built before #406); the server then assumes
-- the legacy host-function set and no features
-- (internal/plugincompat.Resolve).
ALTER TABLE hosts ADD COLUMN agent_support TEXT;

-- plugin_install_blocks: one row per (agent, plugin) whose wanted
-- version the server refused to install because the agent cannot run
-- it. The agent keeps whatever version it had. The row is the visible
-- reason the plugin UI shows next to the agent, and the
-- "log once per (agent, plugin, version)" memory: a reconcile only
-- logs when it inserts the row or changes its version / reason.
-- Deleted when that plugin installs on that agent, or when the wanted
-- version becomes installable.
CREATE TABLE plugin_install_blocks (
    agent_id    TEXT NOT NULL,
    plugin_id   TEXT NOT NULL,
    -- The version that was refused (not the one installed).
    version     TEXT NOT NULL,
    -- Operator-facing, e.g. "needs agent upgrade: missing host_fs_listdir_page".
    reason      TEXT NOT NULL,
    -- JSON array of what the agent lacks.
    missing     TEXT NOT NULL DEFAULT '[]',
    -- Which path refused it: reconcile | manual | marketplace | system.
    source      TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL, -- unix ms
    updated_at  INTEGER NOT NULL, -- unix ms
    PRIMARY KEY (agent_id, plugin_id)
);
