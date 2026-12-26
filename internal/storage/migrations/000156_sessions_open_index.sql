-- Whether a host has an open link: asked with every read of the host.

CREATE INDEX idx_sessions_open ON sessions(host_id) WHERE disconnected_at IS NULL;
