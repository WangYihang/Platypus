-- The signed plugin index (#552, docs/design/plugin-directory.md).
--
-- manifest_sha256_hex: the sha256 of plugin.yaml that the index gives, '' if
-- it gives none.
ALTER TABLE marketplace_plugin_versions ADD COLUMN manifest_sha256_hex TEXT NOT NULL DEFAULT '';

-- When the last signed index that was accepted from an address was made: an
-- older one is refused, and so is one without a signature. It stays when
-- another index is set, for when this one comes back.
CREATE TABLE marketplace_signed_indexes (
    index_url         TEXT PRIMARY KEY,
    generated_at_unix BIGINT NOT NULL
);

-- The versions that the index in use has withdrawn.
CREATE TABLE marketplace_withdrawn (
    plugin_id TEXT NOT NULL,
    version   TEXT NOT NULL,
    reason    TEXT NOT NULL,
    PRIMARY KEY (plugin_id, version)
);
