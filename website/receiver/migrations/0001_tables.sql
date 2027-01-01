-- How many messages came on a day, for the limit of a day.
CREATE TABLE days (
    day TEXT PRIMARY KEY,
    n   INTEGER NOT NULL
) WITHOUT ROWID;

-- How many servers had a value in a week, which is named by its Monday. The
-- field "servers" counts all of them and has the value ''. No message is kept.
CREATE TABLE totals (
    week    TEXT NOT NULL,
    field   TEXT NOT NULL,
    value   TEXT NOT NULL,
    servers INTEGER NOT NULL,
    PRIMARY KEY (week, field, value)
) WITHOUT ROWID;
