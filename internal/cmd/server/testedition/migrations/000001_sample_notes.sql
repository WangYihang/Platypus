CREATE TABLE sample_notes (
    activity_id BIGINT PRIMARY KEY REFERENCES activities(id) ON DELETE CASCADE,
    note        TEXT NOT NULL
);
CREATE TABLE sample_state (id INTEGER PRIMARY KEY, leaders BIGINT NOT NULL DEFAULT 0, restored BIGINT NOT NULL DEFAULT 0);
INSERT INTO sample_state (id) VALUES (1);

CREATE TABLE sample_out (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE
);
