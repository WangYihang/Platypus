-- The name and the description of a plugin of the marketplace in other
-- languages (#552), as JSON by language code: {"zh": {"name": "…"}}.
ALTER TABLE marketplace_plugin_versions ADD COLUMN translations_json TEXT NOT NULL DEFAULT '{}';
