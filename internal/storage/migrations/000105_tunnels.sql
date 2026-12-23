-- Port forwarding (#491, docs/design/port-forwarding.md).
--
-- projects: the project's switch, off by default, and its list of allowed
-- targets, a JSON array in the form of forward.ParseTarget.
--
-- tunnels: the tunnels that may live. Who ends one deletes its row, and the
-- replica that holds it ends it at the next check; the history is in
-- activities. code_hash is the single-use code that connects it, '' once it
-- was used; replica_id is the replica that holds it since. token_id is the
-- browser session or, with is_token, the personal access token it was
-- opened with. Times are Unix milliseconds.
--
-- tunnels:open goes to the builtin project roles operator and admin only.

ALTER TABLE projects ADD COLUMN tunnels_enabled BIGINT NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN tunnel_targets TEXT NOT NULL DEFAULT '[]';

CREATE TABLE tunnels (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    host_id         TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_id        TEXT NOT NULL,
    is_token        BIGINT NOT NULL,
    mode            TEXT NOT NULL,
    code_hash       TEXT NOT NULL,
    code_expires_at BIGINT NOT NULL,
    replica_id      TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    connected_at    BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_tunnels_project ON tunnels(project_id, created_at, id);
CREATE INDEX idx_tunnels_host ON tunnels(host_id);
CREATE INDEX idx_tunnels_user ON tunnels(user_id);

INSERT INTO permissions (slug, resource, description, created_at) VALUES
    ('tunnels:open', 'tunnels', 'Forward ports through hosts to the targets the project allows.', CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_slug, perm_slug)
SELECT slug, 'tunnels:open' FROM roles WHERE slug IN ('operator', 'admin')
ON CONFLICT DO NOTHING;
