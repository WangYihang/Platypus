-- What the server remembers about itself, a JSON value for each key: when the
-- last backup was made (#620) and what the last look for a release said (#639).
CREATE TABLE server_state (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at BIGINT NOT NULL
);
