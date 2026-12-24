-- Personal access tokens for chosen projects (#625,
-- docs/design/access-policies.md).
--
-- all_projects: 1 for a token that works in every project of its owner, as
-- all did before. With 0 it works only in the projects of token_projects,
-- so in none once the last of them is deleted. Its secret_hash is then
-- optoken.LimitedHash, which an older server takes for a wrong secret: it
-- would not know the limit.

ALTER TABLE auth_tokens ADD COLUMN all_projects BIGINT NOT NULL DEFAULT 1;

CREATE TABLE token_projects (
    token_id   TEXT NOT NULL REFERENCES auth_tokens(token_id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (token_id, project_id)
);

CREATE INDEX idx_token_projects_project ON token_projects(project_id);
