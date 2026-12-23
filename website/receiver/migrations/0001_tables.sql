-- One document per server and week; week is its Monday. Deleted after the
-- time that internal/usage/fields.json gives.
CREATE TABLE documents (
    week     TEXT NOT NULL,
    id       TEXT NOT NULL,
    document TEXT NOT NULL,
    PRIMARY KEY (week, id)
) WITHOUT ROWID;
CREATE INDEX documents_id ON documents (id);

-- How many documents came on a day, for the limit of a day.
CREATE TABLE days (
    day TEXT PRIMARY KEY,
    n   INTEGER NOT NULL
) WITHOUT ROWID;

-- What stays: how many servers had a value in a week. The fields "servers",
-- "stayed_4" and "stayed_8" have no value.
CREATE TABLE totals (
    week    TEXT NOT NULL,
    field   TEXT NOT NULL,
    value   TEXT NOT NULL,
    servers INTEGER NOT NULL,
    PRIMARY KEY (week, field, value)
) WITHOUT ROWID;
