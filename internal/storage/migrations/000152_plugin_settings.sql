-- The settings of a plugin on a host (docs/design/plugin-secrets.md). settings
-- is a JSON object that names secrets by id, {"$secret": "sec_..."}, and never
-- has their values. may_do is what the plugin could do when they were saved,
-- as JSON: secrets are not sent to one that can do more.
CREATE TABLE host_plugin_settings (
    host_id        TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    plugin_id      TEXT NOT NULL,
    settings       TEXT NOT NULL,
    schema_version BIGINT NOT NULL,
    may_do         TEXT NOT NULL,
    updated_by     TEXT NOT NULL,
    updated_at     BIGINT NOT NULL,
    PRIMARY KEY (host_id, plugin_id)
);
