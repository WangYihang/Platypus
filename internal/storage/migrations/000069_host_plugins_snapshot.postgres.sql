-- PostgreSQL body of 000069_host_plugins_snapshot.sql (BIGINT flag and
-- unix columns; see that file for what the columns mean).

ALTER TABLE host_plugins ADD COLUMN publisher_key_id TEXT NOT NULL DEFAULT '';
ALTER TABLE host_plugins ADD COLUMN declared_scopes TEXT NOT NULL DEFAULT '';
ALTER TABLE host_plugins ADD COLUMN enabled BIGINT NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1));
ALTER TABLE host_plugins ADD COLUMN reported_at_unix BIGINT NOT NULL DEFAULT 0;

CREATE INDEX idx_host_plugins_by_plugin_state ON host_plugins(plugin_id, state, host_id);
