-- How often a version of a plugin was downloaded on a day, in UTC.
CREATE TABLE downloads (
    plugin  TEXT NOT NULL,
    version TEXT NOT NULL,
    day     TEXT NOT NULL,
    n       INTEGER NOT NULL,
    PRIMARY KEY (plugin, version, day)
) WITHOUT ROWID;

-- The days that were read, also those without a download. estimated is 1 when
-- Cloudflare did not count every request but worked the number out from a part.
CREATE TABLE days (
    day       TEXT PRIMARY KEY,
    estimated INTEGER NOT NULL
) WITHOUT ROWID;
