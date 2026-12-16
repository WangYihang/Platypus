-- Activity log scaling (#427): coalesced read rows and full-text search.
--
-- 1. Coalescing. Read-only actions on an explicit allow-list (list a
--    directory, stat a path, read host info) by the same actor on the
--    same host and target within a short window fold into one row:
--      count          how many calls the row stands for (1 = not coalesced)
--      last_at        time of the latest call folded in (NULL = same as at)
--      coalesce_key   hash of the row's identity (actor, host, target,
--                     action, meta, ...); NULL on rows that never coalesce
--    `at` stays the time of the first call, so the row keeps its place in
--    the (at, id) keyset order. The partial index makes the "latest open
--    row for this key" lookup O(log n) and only holds coalescible rows.
--
-- 2. Full-text search. An external-content FTS5 index over action,
--    target_label and meta replaces the LIKE '%q%' scan, so search cost
--    follows the matches instead of the table size. Triggers keep it in
--    sync; the coalescing UPDATE only touches count / last_at, which the
--    update trigger does not watch, so a coalesced read costs no index
--    write. Existing rows are backfilled with the 'rebuild' command.

ALTER TABLE activities ADD COLUMN count INTEGER NOT NULL DEFAULT 1;
ALTER TABLE activities ADD COLUMN last_at DATETIME;
ALTER TABLE activities ADD COLUMN coalesce_key TEXT;

CREATE INDEX idx_activities_coalesce
    ON activities(coalesce_key, at DESC)
    WHERE coalesce_key IS NOT NULL;

CREATE VIRTUAL TABLE activities_fts USING fts5(
    action,
    target_label,
    meta,
    content='activities',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER activities_fts_ai AFTER INSERT ON activities BEGIN
    INSERT INTO activities_fts(rowid, action, target_label, meta)
    VALUES (new.id, new.action, new.target_label, new.meta);
END;

CREATE TRIGGER activities_fts_ad AFTER DELETE ON activities BEGIN
    INSERT INTO activities_fts(activities_fts, rowid, action, target_label, meta)
    VALUES ('delete', old.id, old.action, old.target_label, old.meta);
END;

CREATE TRIGGER activities_fts_au AFTER UPDATE OF action, target_label, meta ON activities BEGIN
    INSERT INTO activities_fts(activities_fts, rowid, action, target_label, meta)
    VALUES ('delete', old.id, old.action, old.target_label, old.meta);
    INSERT INTO activities_fts(rowid, action, target_label, meta)
    VALUES (new.id, new.action, new.target_label, new.meta);
END;

INSERT INTO activities_fts(activities_fts) VALUES ('rebuild');
