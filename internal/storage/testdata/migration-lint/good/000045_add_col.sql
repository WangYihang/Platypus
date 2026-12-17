-- datetime('now') in a comment is fine
ALTER TABLE hosts ADD COLUMN note TEXT;
CREATE INDEX idx_hosts_note ON hosts(note) WHERE note IS NOT NULL;
